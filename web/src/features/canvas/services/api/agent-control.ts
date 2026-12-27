import { apiBaseURL, apiGet, apiPost, apiPut } from "@/shared/api/client";
import type { CanvasAgentToolResult } from "@/shared/types/canvas-agent";
import type { AgentWorkScope, CanvasAgentActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";

const agentWorkURL = `${apiBaseURL}/agent/work`;
const agentActionsURL = `${apiBaseURL}/agent/actions`;

export function fetchAgentWork(scope: AgentWorkScope, signal?: AbortSignal) {
    return apiGet<CanvasAgentWork>(`${agentWorkURL}?${new URLSearchParams(scope)}`, undefined, signal);
}

export function createAgentWork(
    input: {
        projectId: string;
        conversationId: string;
        version?: number;
        fields?: unknown;
        steps?: unknown;
        runtime?: string;
        execution?: string;
        callId?: string;
    },
    signal?: AbortSignal,
) {
    return apiPost<CanvasAgentWork>(agentWorkURL, input, signal);
}

/** 受工作版本控制的会话状态更新：无 steps 的 set_agent_state 走同一 CAS 用例，不落入只读查询。 */
export function updateAgentWorkState(
    input: {
        projectId: string;
        conversationId: string;
        version: number;
        agentState: Record<string, unknown>;
    },
    signal?: AbortSignal,
) {
    return apiPost<CanvasAgentWork>(agentWorkURL, input, signal);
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

/** Codex 等待调用恢复：claim 领取真实答案/拒绝结果，complete 完成，release 失败放回可重试。 */
export function claimCodexWaiting(input: AgentWorkScope & { waitingCallId: string }, signal?: AbortSignal) {
    return apiPost<CanvasAgentWork>(`${agentWorkURL}/resume`, { ...input, action: "claim" }, signal);
}

export function completeCodexWaiting(input: AgentWorkScope & { waitingCallId: string; resumeEpoch: number }, signal?: AbortSignal) {
    return apiPost<CanvasAgentWork>(`${agentWorkURL}/resume`, { ...input, action: "complete" }, signal);
}

export function releaseCodexWaiting(input: AgentWorkScope & { waitingCallId: string; resumeEpoch: number }, signal?: AbortSignal) {
    return apiPost<CanvasAgentWork>(`${agentWorkURL}/resume`, { ...input, action: "release" }, signal);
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
    decision: "approved" | "rejected" | "cancelled" | "observe" | "undo";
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

export function proposePlatformAction(input: Record<string, unknown>, signal?: AbortSignal) {
    return apiPost<{ approval: { approvalId: string; state: string }; attempt: { state: string; receipt?: string } }>(
        `${agentActionsURL}/propose`,
        input,
        signal,
    );
}

export function queryPlatformAction(input: Record<string, unknown>, signal?: AbortSignal) {
    return apiPost<CanvasAgentToolResult>(`${agentActionsURL}/query`, input, signal);
}
