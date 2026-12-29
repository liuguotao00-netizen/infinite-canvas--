import { useCallback, useEffect, useRef, type MutableRefObject } from "react";
import type { QueryClient } from "@tanstack/react-query";

import { fetchAgentWork, listAgentActions } from "@/features/canvas/services/api/agent-control";
import type { CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import {
    canvasActionsQueryKey,
    canvasWorkQueryKey,
    invalidateCanvasAgentQueries,
} from "./assistant-ui-hooks";
import type { CanvasApprovalFacts } from "../core/canvas-approval-commands";
import type { CanvasApprovalResolution, CanvasApprovalRunProjection } from "../core/canvas-approval-policy";

export function pickRunProjection(
    work: CanvasAgentWork | undefined,
    runs: readonly CanvasApprovalRunProjection[],
): CanvasApprovalRunProjection | null {
    const waitingRunId = work?.waiting?.runId;
    if (!waitingRunId) return null;
    const candidates = runs.filter((item) => item.runId === waitingRunId);
    return candidates.length === 1 ? candidates[0]! : null;
}

/**
 * 交互同步原语 Hook：
 * - 管理表单/审批到期撤钮定时刷新；
 * - 对同一阶段 work/actions/Run 投影失配最多合并回读一次，避免请求风暴；
 * - 提供取消在途查询后拉取最新权威 work/actions 的 `rereadFacts`。
 */
export function useCanvasInteractionSync(input: {
    account: string | undefined;
    projectId: string;
    conversationId: string;
    scopeKey: string;
    queriesEnabled: boolean;
    waiting: CanvasAgentWork["waiting"];
    expiry: string | undefined;
    approvalId: string | undefined;
    resolution: CanvasApprovalResolution;
    workFetching: boolean;
    actionsFetching: boolean;
    queryClient: QueryClient;
    runProjectionsRef: MutableRefObject<readonly CanvasApprovalRunProjection[]>;
    isCurrentScope: () => boolean;
    onClockTick: () => void;
}) {
    const {
        account,
        projectId,
        conversationId,
        scopeKey,
        queriesEnabled,
        waiting,
        expiry,
        approvalId,
        resolution,
        workFetching,
        actionsFetching,
        queryClient,
        runProjectionsRef,
        isCurrentScope,
        onClockTick,
    } = input;

    // 到期立即撤掉旧按钮并触发一次权威回读；无需每秒刷新组件。
    useEffect(() => {
        if (!expiry) return;
        const at = Date.parse(expiry);
        if (!Number.isFinite(at)) return;
        const delay = at - Date.now();
        if (delay <= 0) return;
        const timer = window.setTimeout(onClockTick, Math.min(delay + 10, 2_147_000_000));
        return () => window.clearTimeout(timer);
    }, [approvalId, expiry, onClockTick]);

    // work/actions/Run 投影不一致或过期时，对同一阶段最多合并回读一次，避免循环请求。
    const rereadGuardRef = useRef("");
    const waitingPhaseKey = waiting?.kind === "approval" && waiting.status === "waiting"
        ? `${waiting.id}:${waiting.formId}:${waiting.formVersion}:${waiting.callId}`
        : "";
    useEffect(() => {
        rereadGuardRef.current = "";
    }, [scopeKey]);

    useEffect(() => {
        if (!queriesEnabled) return;
        if (!resolution.needsReread) {
            rereadGuardRef.current = "";
            return;
        }
        if (workFetching || actionsFetching) return;
        const guardKey = `${account || ""}:${waitingPhaseKey}:${resolution.blockedCode || "mismatch"}`;
        if (rereadGuardRef.current === guardKey) return;
        rereadGuardRef.current = guardKey;
        if (account) void invalidateCanvasAgentQueries(queryClient, account, projectId, conversationId);
    }, [queriesEnabled, resolution.needsReread, resolution.blockedCode, waitingPhaseKey, workFetching, actionsFetching, account, projectId, conversationId, queryClient]);

    const rereadFacts = useCallback(async (): Promise<CanvasApprovalFacts | null> => {
        if (!account || !isCurrentScope() || !projectId || !conversationId) return null;
        try {
            const workKey = canvasWorkQueryKey(account, projectId, conversationId);
            const actionsKey = canvasActionsQueryKey(account, projectId, conversationId);
            await Promise.all([queryClient.cancelQueries({ queryKey: workKey }), queryClient.cancelQueries({ queryKey: actionsKey })]);
            if (!isCurrentScope()) return null;
            const [latestWork, latestActions] = await Promise.all([
                queryClient.fetchQuery({ queryKey: workKey, queryFn: ({ signal }) => fetchAgentWork({ projectId, conversationId }, signal), staleTime: 0 }),
                queryClient.fetchQuery({ queryKey: actionsKey, queryFn: ({ signal }) => listAgentActions(projectId, conversationId, signal), staleTime: 0 }),
            ]);
            if (!isCurrentScope()) return null;
            return {
                account,
                projectId,
                conversationId,
                work: latestWork,
                actions: latestActions,
                run: pickRunProjection(latestWork, runProjectionsRef.current),
            };
        } catch {
            return null;
        }
    }, [account, isCurrentScope, projectId, conversationId, queryClient, runProjectionsRef]);

    const reread = useCallback(async () => {
        if (!isCurrentScope()) return;
        await invalidateCanvasAgentQueries(queryClient, account, projectId, conversationId);
    }, [isCurrentScope, account, queryClient, projectId, conversationId]);

    return { rereadFacts, reread };
}
