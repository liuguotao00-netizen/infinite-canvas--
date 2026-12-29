import { useCallback, useEffect, useRef, useState, type MutableRefObject } from "react";
import { App } from "antd";
import type { QueryClient } from "@tanstack/react-query";

import { DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS } from "@/features/canvas/lib/canvas-agent-config";
import { getAgentPermission, updateAgentPermission } from "@/features/canvas/services/api/agent-control";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { CanvasAgentActionCard as ActionCard, CanvasAgentRequoteInput } from "@/features/canvas/types/canvas-agent-work";
import { canvasActionsQueryKey } from "./assistant-ui-hooks";
import {
    canvasApprovalStageKey,
    isCanvasApprovalStageEqual,
    pendingActionBlockedReason,
    resolveCanvasInteraction,
    type CanvasApprovalResolution,
    type CanvasApprovalScope,
} from "../core/canvas-approval-policy";
import {
    requoteCanvasApproval,
    submitCanvasApproval,
    type CanvasApprovalCommandRequest,
    type CanvasApprovalFacts,
} from "../core/canvas-approval-commands";
import type { ScopedActionRunner } from "../core/canvas-interaction-scope";

type UnknownDecision = {
    stageKey: string;
    request: CanvasApprovalCommandRequest;
    reason: string;
};

type UseApprovalInteractionOptions = {
    account?: string;
    projectId: string;
    conversationId: string;
    scope: CanvasApprovalScope;
    scopeKey: string;
    scopeRef: MutableRefObject<CanvasApprovalScope>;
    resolution: CanvasApprovalResolution;
    resolutionRef: MutableRefObject<CanvasApprovalResolution>;
    queryClient: QueryClient;
    runnerRef: MutableRefObject<ScopedActionRunner | null>;
    isCurrentScope: () => boolean;
    readFacts: () => CanvasApprovalFacts;
    rereadFacts: () => Promise<CanvasApprovalFacts | null>;
    reread: () => Promise<void>;
};

function toError(value: unknown, fallback: string) {
    return value instanceof Error ? value : new Error(fallback);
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
 * 审批报价、决定提交、未知态核对与会话自动允许子 Hook：
 * 接入 `ScopedActionRunner` 防重入与防切换画布/会话串写；开启自动允许失败走全局提示。
 */
export function useApprovalInteraction(options: UseApprovalInteractionOptions) {
    const {
        account,
        projectId,
        conversationId,
        scope,
        scopeKey,
        scopeRef,
        resolution,
        resolutionRef,
        queryClient,
        runnerRef,
        isCurrentScope,
        readFacts,
        rereadFacts,
        reread,
    } = options;

    const { message: appMessage } = App.useApp();
    const [decisionPending, setDecisionPending] = useState(false);
    const [requotePending, setRequotePending] = useState(false);
    const [requoteError, setRequoteError] = useState<Error | null>(null);
    const [unknownDecision, setUnknownDecision] = useState<UnknownDecision | null>(null);
    const unknownRef = useRef(unknownDecision);
    unknownRef.current = unknownDecision;

    const activeUnknown = unknownMatchesResolution(unknownDecision, resolution) ? unknownDecision : null;

    useEffect(() => {
        setUnknownDecision(null);
        setRequoteError(null);
        setDecisionPending(false);
        setRequotePending(false);
    }, [scopeKey]);

    useEffect(() => {
        if (!unknownDecision || unknownDecision.request.purpose !== "first") return;
        const currentPending = resolution.pending?.identity ? canvasApprovalStageKey(resolution.pending.identity) : "";
        if (currentPending && currentPending !== unknownDecision.stageKey) setUnknownDecision(null);
    }, [resolution.pending?.identity, unknownDecision]);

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
    }, [scopeRef]);

    const rereadAfterFailure = useCallback(async (request: CanvasApprovalCommandRequest) => {
        const fresh = await rereadFacts();
        if (!fresh || fresh.account !== useUserStore.getState().user?.id) return "unknown" as const;
        return classifyAfterFailure(request, fresh);
    }, [rereadFacts, classifyAfterFailure]);

    const requote = useCallback(async (input: CanvasAgentRequoteInput): Promise<ActionCard> => {
        const runner = runnerRef.current;
        if (!runner || runner.isDisposed()) throw new Error("当前会话未就绪或已切换，请稍后重试");
        if (runner.isInFlight("approval")) throw new Error("当前审批正在处理中，请稍候");
        setRequotePending(true);
        setRequoteError(null);
        try {
            const card = await runner.run("approval", async ({ isCurrent }) => {
                const nextCard = await requoteCanvasApproval({ scope, requote: input, readFacts });
                if (!isCurrent()) return nextCard;
                setUnknownDecision(null);
                const fresh = await rereadFacts();
                if (!fresh && isCurrent()) void reread();
                return nextCard;
            });
            if (!card) {
                throw new Error(runner.isDisposed() ? "当前会话已切换，请重新操作" : "当前审批正在处理中，请稍候");
            }
            return card;
        } catch (error) {
            const nextError = toError(error, "重新报价失败");
            if (isCurrentScope()) setRequoteError(nextError);
            throw nextError;
        } finally {
            if (isCurrentScope()) setRequotePending(false);
        }
    }, [runnerRef, scope, readFacts, rereadFacts, reread, isCurrentScope]);

    const submitDecision = useCallback(async (request: CanvasApprovalCommandRequest): Promise<ActionCard> => {
        const runner = runnerRef.current;
        if (!runner || runner.isDisposed()) throw new Error("当前会话未就绪或已切换，请稍后重试");
        if (runner.isInFlight("approval")) throw new Error("当前审批正在处理中，请稍候");
        const currentUnknown = unknownRef.current;
        if (unknownMatchesResolution(currentUnknown, resolutionRef.current)) {
            throw new Error("提交结果待核对，请先重新核对原审批状态");
        }
        if (!scope.account) throw new Error("请先登录后再确认");
        setDecisionPending(true);
        try {
            const result = await runner.run("approval", async ({ isCurrent }) => {
                const submitted = await submitCanvasApproval({ scope, request, readFacts });
                if (!isCurrent() || !isCurrentScope()) return submitted;
                setUnknownDecision(null);
                const fresh = await rereadFacts();
                if (!isCurrent() || !isCurrentScope()) return submitted;
                if (!fresh) {
                    setUnknownDecision({
                        stageKey: requestStageKey(request),
                        request,
                        reason: "提交结果待核对，请核对原审批状态后再决定",
                    });
                }
                return submitted;
            });
            if (!result) {
                throw new Error(runner.isDisposed() ? "当前会话已切换，请重新操作" : "当前审批正在处理中，请稍候");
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
            if (isCurrentScope()) setDecisionPending(false);
        }
    }, [runnerRef, resolutionRef, scope, readFacts, rereadFacts, rereadAfterFailure, isCurrentScope]);

    const enableSessionAutoPermission = useCallback(async () => {
        const runner = runnerRef.current;
        if (!account || !projectId || !conversationId || !isCurrentScope() || !runner || runner.isDisposed()) {
            const err = new Error("当前会话未就绪，请刷新后重试");
            appMessage.error(err.message);
            throw err;
        }
        try {
            await runner.run("auto-permission", async ({ isCurrent }) => {
                const current = await getAgentPermission(projectId, conversationId);
                if (!isCurrent()) return;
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
                if (!isCurrent()) return;
                await Promise.all([
                    queryClient.invalidateQueries({ queryKey: ["canvas-permission", account, projectId, conversationId] }),
                    queryClient.invalidateQueries({ queryKey: canvasActionsQueryKey(account, projectId, conversationId) }),
                ]);
            });
        } catch (error) {
            const nextError = toError(error, "开启本次对话自动允许失败");
            appMessage.error(nextError.message);
            throw nextError;
        }
    }, [account, appMessage, projectId, conversationId, isCurrentScope, runnerRef, queryClient]);

    const recheckDecision = useCallback(async () => {
        const runner = runnerRef.current;
        const current = unknownRef.current;
        if (!current || !runner || runner.isDisposed() || runner.isInFlight("approval")) return;
        setDecisionPending(true);
        try {
            await runner.run("approval", async ({ isCurrent }) => {
                const fresh = await rereadFacts();
                if (!isCurrent() || !isCurrentScope()) return;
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
            });
        } finally {
            if (isCurrentScope()) setDecisionPending(false);
        }
    }, [runnerRef, rereadFacts, isCurrentScope, scopeRef]);

    return {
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
    };
}
