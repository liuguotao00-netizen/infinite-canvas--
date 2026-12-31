import { apiBaseURL, apiGet, apiPost, apiPut } from "@/shared/api/client";
import type { AgentWorkScope, CanvasAgentActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";

const agentWorkURL = `${apiBaseURL}/agent/work`;
const agentActionsURL = `${apiBaseURL}/agent/actions`;

export function fetchAgentWork(scope: AgentWorkScope, signal?: AbortSignal) {
    return apiGet<CanvasAgentWork>(`${agentWorkURL}?${new URLSearchParams(scope)}`, undefined, signal);
}

export function answerAgentWork(
    input: AgentWorkScope & {
        version: number;
        waitingCallId: string;
        formId: string;
        formVersion: number;
        reject: boolean;
        answers: Record<string, unknown>;
        reason?: string;
    },
    signal?: AbortSignal,
) {
    return apiPost<CanvasAgentWork>(`${agentWorkURL}/answer`, input, signal);
}

/** 用户显式确认纯建议步骤；确认不是授权付款，也不会创建任务。 */
export function acknowledgeAdviceStep(input: AgentWorkScope & { version: number; stepId: string }, signal?: AbortSignal) {
    return apiPost<CanvasAgentWork>(`${agentWorkURL}/advice`, input, signal);
}

export type CanvasAgentPermissionMode = "read_only" | "request_approval" | "auto";

type CanvasAgentPermission = {
    version: number;
    mode: CanvasAgentPermissionMode;
    /** 会话每轮积分上限（微积分，必填 > 0，默认 200 积分；仅 read_only 允许为 0 表示不消费）。 */
    maxCreditsMicrocredits: number;
    /** 每轮最多生成任务数；0 表示不限制，正数最大 9999。 */
    maxGenerationTasks: number;
    /** 每轮视频最多秒数；0 表示不限制，正数最大 9999。 */
    maxVideoSeconds: number;
};

export function getAgentPermission(projectId: string, conversationId: string, signal?: AbortSignal) {
    return apiGet<CanvasAgentPermission>(
        `${apiBaseURL}/agent/permission?${new URLSearchParams({ projectId, conversationId })}`,
        undefined,
        signal,
    );
}

export function updateAgentPermission(input: {
    projectId: string;
    conversationId: string;
    mode: CanvasAgentPermissionMode;
    version: number;
    maxCreditsMicrocredits: number;
    maxGenerationTasks: number;
    maxVideoSeconds: number;
}) {
    return apiPut(`${apiBaseURL}/agent/permission`, input);
}

export function listAgentActions(projectId: string, conversationId: string, signal?: AbortSignal) {
    return apiGet<CanvasAgentActionCard[]>(
        `${agentActionsURL}?${new URLSearchParams({ projectId, conversationId })}`,
        undefined,
        signal,
    );
}

export function decideAgentAction(input: {
    projectId: string;
    conversationId: string;
    approvalId: string;
    version: number;
    digest: string;
    idempotencyKey: string;
    decision: "approved" | "rejected" | "cancelled" | "observe";
    reason: string;
}) {
    return apiPost<CanvasAgentActionCard>(`${agentActionsURL}/decide`, input);
}

export function requoteAgentAction(input: {
    projectId: string;
    conversationId: string;
    approvalId: string;
    version: number;
    digest: string;
    args: Record<string, unknown>;
    selection: { logicalModelId?: string; channelId?: string; modelKey?: string };
}) {
    return apiPost<CanvasAgentActionCard>(`${agentActionsURL}/requote`, input);
}
