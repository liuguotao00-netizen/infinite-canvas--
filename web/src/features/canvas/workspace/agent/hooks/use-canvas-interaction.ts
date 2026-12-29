import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { useUserStore } from "@/shared/stores/use-user-store";
import type { CanvasAssistantMessage, CanvasAgentToolEvent } from "@/shared/types/canvas";
import type {
    CanvasAgentActionCard as ActionCard,
    CanvasAgentRequoteInput,
    CanvasAgentWork,
} from "@/features/canvas/types/canvas-agent-work";
import { useCanvasAgentActions, useCanvasAgentWork } from "./assistant-ui-hooks";
import {
    isCanvasApprovalStageEqual,
    pendingActionBlockedReason,
    resolveCanvasInteraction,
    type CanvasApprovalResolution,
    type CanvasApprovalScope,
    type CanvasApprovalStageIdentity,
} from "../core/canvas-approval-policy";
import type { CanvasApprovalCommandRequest, CanvasApprovalFacts } from "../core/canvas-approval-commands";
import { useCanvasApprovalRecovery } from "./canvas-approval-recovery";
import { ScopedActionRunner } from "../core/canvas-interaction-scope";
import { useApprovalInteraction } from "./use-approval-interaction";
import { pickRunProjection, useCanvasInteractionSync } from "./use-canvas-interaction-sync";
import { useWorkInteraction } from "./use-work-interaction";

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

/**
 * 交互数据层薄聚合 Hook：
 * - 统一查询 work/actions 与审批快照恢复；
 * - 经共享 `ScopedActionRunner` 协调 `useWorkInteraction` 与 `useApprovalInteraction`。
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
    const scopeKey = `${account || ""}:${projectId}:${conversationId}:${runtime}`;
    // 严格遵循 effect-owned 生命周期：每次作用域切换或 StrictMode 重放均装配全新实例，cleanup 不可逆 dispose 并清零，绝不复活已销毁对象。
    const runnerRef = useRef<ScopedActionRunner | null>(null);
    useLayoutEffect(() => {
        const runner = new ScopedActionRunner(scopeKey);
        runnerRef.current = runner;
        return () => {
            runner.dispose();
            if (runnerRef.current === runner) runnerRef.current = null;
        };
    }, [scopeKey]);

    const recovery = useCanvasApprovalRecovery({
        account, projectId, conversationId,
        enabled: Boolean(queriesEnabled && runtime === "api"),
        messages: runtime === "api" ? options.messages || NO_MESSAGES : NO_MESSAGES,
        waiting,
    });
    const runProjectionsRef = useRef(recovery.runProjections);
    runProjectionsRef.current = recovery.runProjections;
    const run = useMemo(() => pickRunProjection(work, recovery.runProjections), [work, recovery.runProjections]);
    const [clockTick, setClockTick] = useState(0);
    const tickClock = useCallback(() => setClockTick((value) => value + 1), []);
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
    const mounted = useRef(false);
    useEffect(() => {
        mounted.current = true;
        return () => { mounted.current = false; };
    }, []);

    const isCurrentScope = useCallback(
        () => Boolean(mounted.current && queriesEnabled && account && scopeRef.current === scope && useUserStore.getState().user?.id === account),
        [queriesEnabled, account, scope],
    );
    const readFacts = useCallback((): CanvasApprovalFacts => ({
        ...factsRef.current,
        account: useUserStore.getState().user?.id,
    }), []);

    const checkPendingDecision = useCallback((identity: CanvasApprovalStageIdentity, decision: "approved" | "rejected") => {
        const current = resolutionRef.current;
        if (current.status !== "ready" || !current.pending?.identity || !isCanvasApprovalStageEqual(current.pending.identity, identity)) {
            return { allowed: false, reason: current.blockedReason || "审批阶段已变化，请重新同步后确认" };
        }
        const blocked = pendingActionBlockedReason(current.pending, decision);
        return blocked ? { allowed: false, reason: blocked } : { allowed: true };
    }, []);

    const expiry = resolution.canAnswerForm ? form?.expires : resolution.pending?.card.approval.expiresAt;
    const { rereadFacts, reread } = useCanvasInteractionSync({
        account, projectId, conversationId, scopeKey, queriesEnabled, waiting, expiry,
        approvalId: resolution.pending?.card.approval.approvalId,
        resolution, workFetching: workQuery.isFetching, actionsFetching: actionsQuery.isFetching,
        queryClient, runProjectionsRef, isCurrentScope, onClockTick: tickClock,
    });
    const resync = useCallback(async () => {
        recovery.resync();
        await reread();
    }, [recovery, reread]);

    const workInteraction = useWorkInteraction({
        account, projectId, conversationId, scope, scopeKey, queryClient, runnerRef, isCurrentScope, readFacts, reread,
    });
    const approvalInteraction = useApprovalInteraction({
        account, projectId, conversationId, scope, scopeKey, scopeRef, resolution, resolutionRef,
        queryClient, runnerRef, isCurrentScope, readFacts, rereadFacts, reread,
    });

    return {
        account, scope, work, form, waiting, actions, resolution,
        workLoading: workQuery.isLoading,
        actionsLoading: actionsQuery.isLoading,
        workError: workQuery.error instanceof Error ? workQuery.error : null,
        actionsError: actionsQuery.error instanceof Error ? actionsQuery.error : null,
        ...workInteraction,
        ...approvalInteraction,
        ...(runtime === "api" && recovery.recoveredTool ? { recoveredTool: recovery.recoveredTool } : {}),
        reread, resync, readFacts, checkPendingDecision,
    };
}
