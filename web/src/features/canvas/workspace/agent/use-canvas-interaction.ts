import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS } from "@/features/canvas/lib/canvas-agent-config";
import { acknowledgeAdviceStep, answerAgentWork, fetchAgentWork, getAgentPermission, listAgentActions, updateAgentPermission } from "@/features/canvas/services/api/agent-control";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { CanvasAssistantMessage, CanvasAgentToolEvent } from "@/shared/types/canvas";
import type {
    CanvasAgentActionCard as ActionCard,
    CanvasAgentRequoteInput,
    CanvasAgentWork,
} from "@/features/canvas/types/canvas-agent-work";
import {
    canvasActionsQueryKey,
    canvasWorkQueryKey,
    invalidateCanvasAgentQueries,
    useCanvasAgentActions,
    useCanvasAgentWork,
} from "./assistant-ui-hooks";
import {
    isCanvasApprovalStageEqual,
    canvasApprovalStageKey,
    pendingActionBlockedReason,
    resolveCanvasInteraction,
    type CanvasApprovalResolution,
    type CanvasApprovalRunProjection,
    type CanvasApprovalScope,
    type CanvasApprovalStageIdentity,
} from "./canvas-approval-policy";
import {
    requoteCanvasApproval,
    submitCanvasApproval,
    type CanvasApprovalCommandRequest,
    type CanvasApprovalFacts,
} from "./canvas-approval-commands";
import { useCanvasApprovalRecovery } from "./canvas-approval-recovery";

const NO_MESSAGES: readonly CanvasAssistantMessage[] = [];

type CanvasInteractionOptions = {
    projectId: string;
    conversationId: string;
    runtime: "api" | "external";
    enabled?: boolean;
    /** 未物化空白草稿在服务端尚无画布记录，为 true 时禁用 work/actions 查询与轮询。 */
    isDraftProject?: boolean;
    /** API 会话消息：供审批投影恢复使用；Codex 不传。 */
    messages?: readonly CanvasAssistantMessage[];
};

export type CanvasInteractionController = {
    account?: string;
    scope: CanvasApprovalScope;
    work?: CanvasAgentWork;
    form?: CanvasAgentWork["form"];
    waiting?: CanvasAgentWork["waiting"];
    actions: ActionCard[];
    resolution: CanvasApprovalResolution;
    workLoading: boolean;
    actionsLoading: boolean;
    workError: Error | null;
    actionsError: Error | null;
    submitAnswers: (input: { reject?: boolean; answers?: Record<string, unknown>; reason?: string }) => Promise<void>;
    answerPending: boolean;
    answerError: Error | null;
    acknowledge: (stepId: string) => Promise<void>;
    acknowledgePending: boolean;
    acknowledgeError: Error | null;
    requote: (input: CanvasAgentRequoteInput) => Promise<ActionCard>;
    requotePending: boolean;
    requoteError: Error | null;
    submitDecision: (request: CanvasApprovalCommandRequest) => Promise<ActionCard>;
    decisionPending: boolean;
    decisionUnknown: boolean;
    decisionUnknownReason?: string;
    recheckDecision: () => Promise<void>;
    enableSessionAutoPermission?: () => Promise<void>;
    approvalBusy: boolean;
    /** 已校验 Run 快照投影恢复出的工具事实，仅用于把当前审批绑定到 Runtime Part。 */
    recoveredTool?: CanvasAgentToolEvent;
    reread: () => Promise<void>;
    resync: () => Promise<void>;
    readFacts: () => CanvasApprovalFacts;
    checkPendingDecision: (identity: CanvasApprovalStageIdentity, decision: "approved" | "rejected") => { allowed: boolean; reason?: string };
};

type UnknownDecision = {
    stageKey: string;
    request: CanvasApprovalCommandRequest;
    reason: string;
};

function toError(value: unknown, fallback: string) {
    return value instanceof Error ? value : new Error(fallback);
}

function pickRunProjection(work: CanvasAgentWork | undefined, runs: readonly CanvasApprovalRunProjection[]) {
    const waitingRunId = work?.waiting?.runId;
    if (!waitingRunId) return null;
    const candidates = runs.filter((item) => item.runId === waitingRunId);
    return candidates.length === 1 ? candidates[0]! : null;
}

function requestStageKey(request: CanvasApprovalCommandRequest) {
    return request.purpose === "first"
        ? canvasApprovalStageKey(request.identity)
        : `follow:${request.purpose}:${request.approvalId}`;
}

function unknownMatchesResolution(unknown: UnknownDecision | null, resolution: CanvasApprovalResolution) {
    if (!unknown) return false;
    const request = unknown.request;
    if (request.purpose === "first") {
        return Boolean(resolution.pending?.identity && canvasApprovalStageKey(resolution.pending.identity) === unknown.stageKey);
    }
    return resolution.cards.some((card) => card.card.approval.approvalId === request.approvalId);
}

/**
 * 交互数据层：唯一挂载的查询/提交协调器。
 * - work/actions 查询按账号、项目、会话隔离；轮询只作断线恢复。
 * - 审批决定统一经业务命令层；提交失败先回读原审批与尝试，未确认时进入“仅可核对”状态。
 * - 表单回答、建议确认与重新报价有各自语义，均不能激活首次批准。
 */
export function useCanvasInteraction(options: CanvasInteractionOptions): CanvasInteractionController {
    const { projectId, conversationId, runtime, enabled = true, isDraftProject = false } = options;
    const queriesEnabled = Boolean(enabled && !isDraftProject);
    const account = useUserStore((state) => state.user?.id);
    const queryClient = useQueryClient();
    const workQuery = useCanvasAgentWork(projectId, conversationId, queriesEnabled);
    const actionsQuery = useCanvasAgentActions(projectId, conversationId, queriesEnabled);
    const work = workQuery.data;
    const actions = actionsQuery.data ?? [];
    const form = work?.form;
    const waiting = work?.waiting;

    const scope = useMemo<CanvasApprovalScope>(() => ({ account, projectId, conversationId, runtime }), [account, projectId, conversationId, runtime]);
    const recovery = useCanvasApprovalRecovery({
        account,
        projectId,
        conversationId,
        enabled: Boolean(queriesEnabled && runtime === "api"),
        messages: runtime === "api" ? options.messages || NO_MESSAGES : NO_MESSAGES,
        waiting,
    });
    const runProjectionsRef = useRef(recovery.runProjections);
    runProjectionsRef.current = recovery.runProjections;
    const run = useMemo(() => pickRunProjection(work, recovery.runProjections), [work, recovery.runProjections]);
    const [clockTick, setClockTick] = useState(0);
    const now = useMemo(() => Date.now(), [clockTick, work, actionsQuery.data, run]);
    const resolution = useMemo(
        () => resolveCanvasInteraction({ scope, work, actions: actionsQuery.data, run, now }),
        [scope, work, actionsQuery.data, run, now],
    );

    const factsRef = useRef<CanvasApprovalFacts>({ account, projectId, conversationId, work, actions: actionsQuery.data, run });
    factsRef.current = { account, projectId, conversationId, work, actions: actionsQuery.data, run };
    const resolutionRef = useRef(resolution);
    resolutionRef.current = resolution;
    const scopeRef = useRef(scope);
    scopeRef.current = scope;
    const scopeKey = `${account || ""}:${projectId}:${conversationId}:${runtime}`;
    const previousScopeKeyRef = useRef(scopeKey);

    const readFacts = useCallback((): CanvasApprovalFacts => {
        const latestAccount = useUserStore.getState().user?.id;
        const facts = factsRef.current;
        return { ...facts, account: latestAccount };
    }, []);

    const checkPendingDecision = useCallback((identity: CanvasApprovalStageIdentity, decision: "approved" | "rejected") => {
        const current = resolutionRef.current;
        if (current.status !== "ready" || !current.pending?.identity || !isCanvasApprovalStageEqual(current.pending.identity, identity)) {
            return { allowed: false, reason: current.blockedReason || "审批阶段已变化，请重新同步后确认" };
        }
        const blocked = pendingActionBlockedReason(current.pending, decision);
        return blocked ? { allowed: false, reason: blocked } : { allowed: true };
    }, []);

    const answerPendingRef = useRef(false);
    const [answerPending, setAnswerPending] = useState(false);
    const [answerError, setAnswerError] = useState<Error | null>(null);
    const acknowledgePendingRef = useRef(false);
    const [acknowledgePending, setAcknowledgePending] = useState(false);
    const [acknowledgeError, setAcknowledgeError] = useState<Error | null>(null);
    const approvalBusyRef = useRef(false);
    const [decisionPending, setDecisionPending] = useState(false);
    const [requotePending, setRequotePending] = useState(false);
    const [requoteError, setRequoteError] = useState<Error | null>(null);
    const [unknownDecision, setUnknownDecision] = useState<UnknownDecision | null>(null);
    const unknownRef = useRef(unknownDecision);
    unknownRef.current = unknownDecision;

    const activeUnknown = unknownMatchesResolution(unknownDecision, resolution) ? unknownDecision : null;

    const mounted = useRef(false);
    useEffect(() => {
        mounted.current = true;
        return () => { mounted.current = false; };
    }, []);
    const isCurrentScope = useCallback(() => Boolean(mounted.current && queriesEnabled && account && scopeRef.current === scope && useUserStore.getState().user?.id === account), [queriesEnabled, account, scope]);
    const fetchApprovalQueries = useCallback(async (accountNow: string) => {
        if (!isCurrentScope() || accountNow !== account) throw new Error("会话已切换");
        const workKey = canvasWorkQueryKey(accountNow, projectId, conversationId);
        const actionsKey = canvasActionsQueryKey(accountNow, projectId, conversationId);
        await Promise.all([queryClient.cancelQueries({ queryKey: workKey }), queryClient.cancelQueries({ queryKey: actionsKey })]);
        if (!isCurrentScope()) throw new Error("会话已切换");
        const [latestWork, latestActions] = await Promise.all([
            queryClient.fetchQuery({ queryKey: workKey, queryFn: ({ signal }) => fetchAgentWork({ projectId, conversationId }, signal), staleTime: 0 }),
            queryClient.fetchQuery({ queryKey: actionsKey, queryFn: ({ signal }) => listAgentActions(projectId, conversationId, signal), staleTime: 0 }),
        ]);
        if (!isCurrentScope()) throw new Error("会话已切换");
        return { work: latestWork, actions: latestActions };
    }, [account, isCurrentScope, queryClient, projectId, conversationId]);

    const rereadFacts = useCallback(async (): Promise<CanvasApprovalFacts | null> => {
        const accountNow = account;
        if (!accountNow || !isCurrentScope() || !projectId || !conversationId) return null;
        try {
            const latest = await fetchApprovalQueries(accountNow);
            return {
                account: accountNow,
                projectId,
                conversationId,
                work: latest.work,
                actions: latest.actions,
                run: pickRunProjection(latest.work, runProjectionsRef.current),
            };
        } catch {
            return null;
        }
    }, [account, isCurrentScope, fetchApprovalQueries, projectId, conversationId]);

    const reread = useCallback(async () => {
        if (!isCurrentScope()) return;
        await invalidateCanvasAgentQueries(queryClient, account, projectId, conversationId);
    }, [isCurrentScope, account, queryClient, projectId, conversationId]);

    // 服务端已提交的版本不能被提交前发起的轮询或读副本的旧响应降级。
    const publishWork = useCallback(async (next: CanvasAgentWork) => {
        if (!isCurrentScope()) return;
        const key = canvasWorkQueryKey(account, projectId, conversationId);
        await queryClient.cancelQueries({ queryKey: key });
        if (!isCurrentScope()) return;
        queryClient.setQueryData<CanvasAgentWork>(key, (old) => old && old.version > next.version ? old : next);
        void reread();
    }, [account, projectId, conversationId, isCurrentScope, queryClient, reread]);

    const resync = useCallback(async () => {
        recovery.resync();
        await reread();
    }, [recovery, reread]);

    // 切换账号/项目/会话时清除旧阶段的在途与未知状态；迟到结果只更新原范围缓存。
    useEffect(() => {
        if (previousScopeKeyRef.current === scopeKey) return;
        previousScopeKeyRef.current = scopeKey;
        setUnknownDecision(null);
        setAnswerError(null);
        setAcknowledgeError(null);
        setRequoteError(null);
        rereadGuardRef.current = "";
    }, [scopeKey]);

    /** 失败回读后只对“确认仍是同一可执行阶段”的结果允许按原键显式重试。 */
    const classifyAfterFailure = useCallback((request: CanvasApprovalCommandRequest, fresh: CanvasApprovalFacts): "retryable" | "changed" | "unknown" => {
        const freshResolution = resolveCanvasInteraction({
            scope: { ...scopeRef.current, account: fresh.account },
            work: fresh.work,
            actions: fresh.actions,
            run: fresh.run,
            now: Date.now(),
        });
        if (request.purpose === "first") {
            if (freshResolution.status === "ready"
                && freshResolution.pending?.identity
                && isCanvasApprovalStageEqual(freshResolution.pending.identity, request.identity)
                && !pendingActionBlockedReason(freshResolution.pending, request.decision)) {
                return "retryable";
            }
            if (freshResolution.status === "syncing" || freshResolution.needsReread) return "unknown";
            return "changed";
        }
        const kind = request.purpose === "resume" ? "resumable" : "recoverable";
        if (freshResolution.cards.some((card) => card.kind === kind && card.card.approval.approvalId === request.approvalId && card.canApprove)) return "retryable";
        if (freshResolution.status === "syncing" || freshResolution.needsReread) return "unknown";
        return "changed";
    }, []);

    /** 提交失败先回读原审批与尝试；回读失败或无法确认原阶段时进入仅核对状态。 */
    const rereadAfterFailure = useCallback(async (request: CanvasApprovalCommandRequest) => {
        const fresh = await rereadFacts();
        if (!fresh || fresh.account !== useUserStore.getState().user?.id) return "unknown" as const;
        return classifyAfterFailure(request, fresh);
    }, [rereadFacts, classifyAfterFailure]);

    // 到期立即撤掉旧按钮并触发一次权威回读；无需每秒刷新组件。
    const expiry = resolution.canAnswerForm ? form?.expires : resolution.pending?.card.approval.expiresAt;
    useEffect(() => {
        if (!expiry) return;
        const at = Date.parse(expiry);
        if (!Number.isFinite(at)) return;
        const delay = at - Date.now();
        if (delay <= 0) return;
        const timer = window.setTimeout(() => setClockTick((value) => value + 1), Math.min(delay + 10, 2_147_000_000));
        return () => window.clearTimeout(timer);
    }, [resolution.pending?.card.approval.approvalId, expiry]);

    // work/actions/Run 投影不一致或过期时，对同一阶段最多合并回读一次，避免循环请求。
    const rereadGuardRef = useRef("");
    const waitingPhaseKey = waiting?.kind === "approval" && waiting.status === "waiting"
        ? `${waiting.id}:${waiting.formId}:${waiting.formVersion}:${waiting.callId}`
        : "";
    useEffect(() => {
        if (!queriesEnabled) return;
        if (!resolution.needsReread) {
            rereadGuardRef.current = "";
            return;
        }
        if (workQuery.isFetching || actionsQuery.isFetching) return;
        const guardKey = `${account || ""}:${waitingPhaseKey}:${resolution.blockedCode || "mismatch"}`;
        if (rereadGuardRef.current === guardKey) return;
        rereadGuardRef.current = guardKey;
        const currentAccount = account;
        if (currentAccount) void invalidateCanvasAgentQueries(queryClient, currentAccount, projectId, conversationId);
    }, [queriesEnabled, resolution.needsReread, resolution.blockedCode, waitingPhaseKey, workQuery.isFetching, actionsQuery.isFetching, account, projectId, conversationId, queryClient]);

    useEffect(() => {
        if (!unknownDecision) return;
        if (unknownDecision.request.purpose !== "first") return;
        const currentPending = resolution.pending?.identity ? canvasApprovalStageKey(resolution.pending.identity) : "";
        if (currentPending && currentPending !== unknownDecision.stageKey) setUnknownDecision(null);
    }, [resolution.pending?.identity, unknownDecision]);

    const submitAnswers = useCallback(async (input: { reject?: boolean; answers?: Record<string, unknown>; reason?: string }) => {
        if (answerPendingRef.current) throw new Error("表单正在提交，请稍候");
        const facts = readFacts();
        if (!scope.account || facts.account !== scope.account) throw new Error("账号已切换，请重新确认");
        if (!facts.work?.form) throw new Error("当前没有待回答表单");
        const currentForm = facts.work.form;
        const currentWaiting = facts.work.waiting;
        const freshResolution = resolveCanvasInteraction({ scope, work: facts.work, actions: facts.actions, run: facts.run, now: Date.now() });
        if (!freshResolution.canAnswerForm) throw new Error("表单已回答或已失效，请刷新");
        if (!currentWaiting || currentWaiting.status !== "waiting" || currentWaiting.kind === "approval") throw new Error("等待调用不在可回答状态，请刷新");
        answerPendingRef.current = true;
        setAnswerPending(true);
        setAnswerError(null);
        try {
            const next = await answerAgentWork({
                projectId,
                conversationId,
                version: facts.work.version,
                waitingCallId: currentWaiting.id,
                formId: currentForm.id,
                formVersion: currentForm.version,
                reject: Boolean(input.reject),
                answers: input.answers || {},
                ...(input.reject ? { reason: input.reason || "用户拒绝回答表单" } : {}),
            });
            await publishWork(next);
        } catch (error) {
            const nextError = toError(error, "提交回答失败");
            setAnswerError(nextError);
            throw nextError;
        } finally {
            answerPendingRef.current = false;
            setAnswerPending(false);
        }
    }, [projectId, conversationId, publishWork, readFacts, scope]);

    const acknowledge = useCallback(async (stepId: string) => {
        if (acknowledgePendingRef.current) return;
        const facts = readFacts();
        if (!scope.account || facts.account !== scope.account) throw new Error("账号已切换，请重新确认");
        if (!facts.work) throw new Error("执行进度尚未就绪");
        acknowledgePendingRef.current = true;
        setAcknowledgePending(true);
        setAcknowledgeError(null);
        try {
            const next = await acknowledgeAdviceStep({ projectId, conversationId, version: facts.work.version, stepId });
            await publishWork(next);
        } catch (error) {
            const nextError = toError(error, "确认建议失败");
            setAcknowledgeError(nextError);
            throw nextError;
        } finally {
            acknowledgePendingRef.current = false;
            setAcknowledgePending(false);
        }
    }, [projectId, conversationId, publishWork, readFacts, scope]);

    const requote = useCallback(async (input: CanvasAgentRequoteInput) => {
        if (approvalBusyRef.current) throw new Error("当前审批正在处理中，请稍候");
        approvalBusyRef.current = true;
        setRequotePending(true);
        setRequoteError(null);
        try {
            const card = await requoteCanvasApproval({ scope, requote: input, readFacts });
            setUnknownDecision(null);
            const fresh = await rereadFacts();
            if (!fresh) void reread();
            return card;
        } catch (error) {
            const nextError = toError(error, "重新报价失败");
            setRequoteError(nextError);
            throw nextError;
        } finally {
            approvalBusyRef.current = false;
            setRequotePending(false);
        }
    }, [scope, readFacts, rereadFacts, reread]);

    const submitDecision = useCallback(async (request: CanvasApprovalCommandRequest) => {
        if (approvalBusyRef.current) throw new Error("当前审批正在处理中，请稍候");
        const currentUnknown = unknownRef.current;
        if (unknownMatchesResolution(currentUnknown, resolutionRef.current)) {
            throw new Error("提交结果待核对，请先重新核对原审批状态");
        }
        if (!scope.account) throw new Error("请先登录后再确认");
        approvalBusyRef.current = true;
        setDecisionPending(true);
        try {
            const result = await submitCanvasApproval({ scope, request, readFacts });
            if (!isCurrentScope()) return result;
            setUnknownDecision(null);
            const fresh = await rereadFacts();
            // 切走会话/项目或切到历史视图时 rereadFacts 返回 null，不应误判为提交结果未知。
            if (!isCurrentScope()) return result;
            if (!fresh) {
                setUnknownDecision({
                    stageKey: requestStageKey(request),
                    request,
                    reason: "提交结果待核对，请核对原审批状态后再决定",
                });
            }
            return result;
        } catch (error) {
            const outcome = await rereadAfterFailure(request);
            if (isCurrentScope() && outcome === "unknown") {
                setUnknownDecision({
                    stageKey: requestStageKey(request),
                    request,
                    reason: "提交结果待核对，请核对原审批状态后再决定",
                });
            }
            throw toError(error, "提交审批决定失败");
        } finally {
            approvalBusyRef.current = false;
            setDecisionPending(false);
        }
    }, [scope, readFacts, rereadFacts, reread, rereadAfterFailure, isCurrentScope]);

    const enableSessionAutoPermission = useCallback(async () => {
        if (!account || !projectId || !conversationId || !isCurrentScope()) throw new Error("当前会话未就绪，请刷新后重试");
        const current = await getAgentPermission(projectId, conversationId);
        if (current.mode !== "auto") {
            await updateAgentPermission({
                projectId,
                conversationId,
                mode: "auto",
                version: current.version,
                maxCreditsMicrocredits: (current.maxCreditsMicrocredits ?? 0) > 0
                    ? current.maxCreditsMicrocredits
                    : DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS,
                maxGenerationTasks: current.maxGenerationTasks ?? 0,
                maxVideoSeconds: current.maxVideoSeconds ?? 0,
            });
        }
        await Promise.all([
            queryClient.invalidateQueries({ queryKey: ["canvas-permission", account, projectId, conversationId] }),
            queryClient.invalidateQueries({ queryKey: canvasActionsQueryKey(account, projectId, conversationId) }),
        ]);
    }, [account, projectId, conversationId, isCurrentScope, queryClient]);

    const recheckDecision = useCallback(async () => {
        const current = unknownRef.current;
        if (!current) return;
        if (approvalBusyRef.current) return;
        approvalBusyRef.current = true;
        setDecisionPending(true);
        try {
            const fresh = await rereadFacts();
            if (!isCurrentScope()) return;
            if (!fresh) {
                setUnknownDecision({ ...current, reason: "核对失败，请稍后重新核对原审批状态" });
                return;
            }
            const freshResolution = resolveCanvasInteraction({
                scope: { ...scopeRef.current, account: fresh.account },
                work: fresh.work,
                actions: fresh.actions,
                run: fresh.run,
                now: Date.now(),
            });
            if (current.request.purpose === "first") {
                if (freshResolution.status === "syncing" || freshResolution.needsReread) {
                    setUnknownDecision({ ...current, reason: "原审批仍在核对中，暂时不能再次提交" });
                    return;
                }
                setUnknownDecision(null);
                return;
            }
            const unknownRequest = current.request;
            if (freshResolution.cards.some((card) => card.card.approval.approvalId === unknownRequest.approvalId)) {
                setUnknownDecision(null);
            } else if (freshResolution.status === "syncing" || freshResolution.needsReread) {
                setUnknownDecision({ ...current, reason: "原操作仍在核对中，暂时不能再次提交" });
            } else {
                setUnknownDecision(null);
            }
        } finally {
            approvalBusyRef.current = false;
            setDecisionPending(false);
        }
    }, [rereadFacts, isCurrentScope]);

    return {
        account,
        scope,
        work,
        form,
        waiting,
        actions,
        resolution,
        workLoading: workQuery.isLoading,
        actionsLoading: actionsQuery.isLoading,
        workError: workQuery.error instanceof Error ? workQuery.error : null,
        actionsError: actionsQuery.error instanceof Error ? actionsQuery.error : null,
        submitAnswers,
        answerPending,
        answerError,
        acknowledge,
        acknowledgePending,
        acknowledgeError,
        requote,
        requotePending,
        requoteError,
        submitDecision,
        decisionPending,
        decisionUnknown: Boolean(activeUnknown),
        ...(activeUnknown ? { decisionUnknownReason: activeUnknown.reason } : {}),
        recheckDecision,
        enableSessionAutoPermission,
        approvalBusy: decisionPending || requotePending,
        ...(runtime === "api" && recovery.recoveredTool ? { recoveredTool: recovery.recoveredTool } : {}),
        reread,
        resync,
        readFacts,
        checkPendingDecision,
    };
}
