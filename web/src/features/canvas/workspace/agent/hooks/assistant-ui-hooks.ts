import { useQuery, type QueryClient, replaceEqualDeep } from "@tanstack/react-query";
import type { CanvasAgentWork, CanvasAgentActionCard } from "@/features/canvas/types/canvas-agent-work";
import { listAgentActions } from "@/features/canvas/services/api/agent-control";
import { fetchAgentWork } from "../core/canvas-agent-work";
import { useUserStore } from "@/shared/stores/use-user-store";
import {
    AGENT_ACTIONS_ACTIVE_POLL_MS,
    AGENT_WORK_ACTIVE_POLL_MS,
    agentPollInterval,
    hasActiveAgentActions,
    hasActiveAgentWork,
} from "../core/canvas-agent-polling";

/** 同一查询键只接受向前推进的版本；提交后迟到的旧 GET 不得恢复待答或待批。 */
function shareWork(old: unknown, next: unknown): CanvasAgentWork {
    const previous = old as CanvasAgentWork | undefined;
    const incoming = next as CanvasAgentWork;
    if (previous && (previous.version > incoming.version || (previous.version === incoming.version && previous.form?.state !== "waiting_input" && previous.form?.id === incoming.form?.id && incoming.form?.state === "waiting_input"))) return previous;
    return replaceEqualDeep(previous, incoming);
}

function shareActions(old: unknown, next: unknown): CanvasAgentActionCard[] {
    const previous = old as CanvasAgentActionCard[] | undefined;
    const incoming = next as CanvasAgentActionCard[];
    if (!previous?.length) return incoming;
    const byId = new Map(previous.map((item) => [item.approval.approvalId, item]));
    return replaceEqualDeep(previous, incoming.map((item) => {
        const prior = byId.get(item.approval.approvalId);
        if (!prior || prior.intent.runId !== item.intent.runId || prior.intent.callId !== item.intent.callId) return item;
        if (prior.intent.version > item.intent.version || (prior.approval.state !== "pending" && item.approval.state === "pending")
            || (prior.attempt.state === "undone" && item.attempt.state === "completed")) return prior;
        return item;
    }));
}

export function canvasActionsQueryKey(account: string | undefined, projectId: string, conversationId: string) {
    return ["canvas-actions", account, projectId, conversationId] as const;
}

export function canvasWorkQueryKey(account: string | undefined, projectId: string, conversationId: string) {
    return ["agent-work", account, projectId, conversationId] as const;
}

/** 查询键按账号、项目、会话隔离；轮询只作事件断线后的恢复兜底：有待处理审批时短间隔，空闲退到低频，页面隐藏时暂停。 */
export function useCanvasAgentActions(projectId: string, conversationId: string, enabled = true) {
    const account = useUserStore((state) => state.user?.id);
    return useQuery<CanvasAgentActionCard[]>({
        queryKey: canvasActionsQueryKey(account, projectId, conversationId),
        enabled: Boolean(enabled && account && projectId && conversationId),
        refetchInterval: (query) => agentPollInterval(hasActiveAgentActions(query.state.data as CanvasAgentActionCard[] | undefined), AGENT_ACTIONS_ACTIVE_POLL_MS),
        refetchIntervalInBackground: false,
        refetchOnWindowFocus: true,
        structuralSharing: shareActions,
        queryFn: ({ signal }) => listAgentActions(projectId, conversationId, signal),
    });
}

export function useCanvasAgentWork(projectId: string, conversationId: string, enabled = true) {
    const account = useUserStore((state) => state.user?.id);
    return useQuery<CanvasAgentWork>({
        queryKey: canvasWorkQueryKey(account, projectId, conversationId),
        enabled: Boolean(enabled && account && projectId && conversationId),
        refetchInterval: (query) => agentPollInterval(hasActiveAgentWork(query.state.data as CanvasAgentWork | undefined), AGENT_WORK_ACTIVE_POLL_MS),
        refetchIntervalInBackground: false,
        refetchOnWindowFocus: true,
        structuralSharing: shareWork,
        queryFn: ({ signal }) => fetchAgentWork({ projectId, conversationId }, signal),
    });
}

export function invalidateCanvasAgentQueries(queryClient: QueryClient, account: string | undefined, projectId: string, conversationId: string) {
    return Promise.all([
        queryClient.invalidateQueries({ queryKey: canvasActionsQueryKey(account, projectId, conversationId) }),
        queryClient.invalidateQueries({ queryKey: canvasWorkQueryKey(account, projectId, conversationId) }),
    ]);
}
