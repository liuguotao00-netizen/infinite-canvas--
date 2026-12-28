import type { z } from "zod";

import {
    AGENT_RUN_EVENT_KINDS,
    type AgentEphemeralDelta,
    type AgentRunEvent,
    type AgentRunSnapshot,
    type agentModelSelectionSchema,
    type agentRunStatusSchema,
    type canvasChangedPayloadSchema,
    type canvasUndonePayloadSchema,
    type toolCompletedPayloadSchema,
    type toolDeferredPayloadSchema,
    type toolFailedPayloadSchema,
    type toolPendingPayloadSchema,
    type toolStartedPayloadSchema,
    type undoAgentCanvasStepResponseSchema,
    type waitingCallPayloadSchema,
} from "./schemas";

export { AGENT_RUN_EVENT_KINDS };

export type AgentRunStatus = z.infer<typeof agentRunStatusSchema>;

/** 判断 Run 状态是否为终态（终态后不再期待新的非终态回退）。 */
export function isAgentRunTerminalStatus(status: AgentRunStatus): boolean {
    return status === "completed" || status === "failed" || status === "cancelled";
}

type AgentModelSelection = z.infer<typeof agentModelSelectionSchema>;

type CanvasAgentRunReference = {
    id?: string;
    type?: string;
    title?: string;
    label?: string;
};

type CanvasAgentRunSkillSelection = {
    id: string;
    name?: string;
    source?: "system" | "user" | string;
};

export type CreateCanvasAgentRunInput = {
    conversationId: string;
    projectId: string;
    prompt: string;
    references?: CanvasAgentRunReference[];
    selectedNodeIds?: string[];
    selectedSkillIds?: CanvasAgentRunSkillSelection[];
    modelSelection?: AgentModelSelection;
    textModel?: string;
    textChannelId?: string;
    textThinkingLevel?: string;
    maxCredits?: number;
    maxSteps?: number;
    maxGenerationTasks?: number;
    maxVideoSeconds?: number;
    expectedRevision?: number;
    idempotencyKey: string;
    enableVideoAnalysis?: boolean;
};

/** 以下全部服务端契约类型单一权威推导自 ./schemas 中的 Zod v4 定义。 */
export type ToolStartedPayload = z.infer<typeof toolStartedPayloadSchema>;
export type ToolPendingPayload = z.infer<typeof toolPendingPayloadSchema>;
export type ToolCompletedPayload = z.infer<typeof toolCompletedPayloadSchema>;
export type ToolFailedPayload = z.infer<typeof toolFailedPayloadSchema>;
export type ToolDeferredPayload = z.infer<typeof toolDeferredPayloadSchema>;
export type AgentWaitingCallPayload = z.infer<typeof waitingCallPayloadSchema>;
export type AgentCanvasChangedPayload = z.infer<typeof canvasChangedPayloadSchema>;
export type AgentCanvasUndonePayload = z.infer<typeof canvasUndonePayloadSchema>;

/** 单步画布 CAS 撤销请求体（POST /api/v1/agent/runs/:id/undo）。 */
export type UndoAgentCanvasStepInput = {
    stepId: string;
    expectedSnapshotHash: string;
    reason?: string;
};

/** 单步画布 CAS 撤销成功响应体。 */
export type UndoAgentCanvasStepResult = z.infer<typeof undoAgentCanvasStepResponseSchema>;

export type AgentRunEventKind = (typeof AGENT_RUN_EVENT_KINDS)[number];

export type AgentRunEventPayloads = {
    [K in AgentRunEventKind]: Extract<AgentRunEvent, { kind: K }>["payload"];
};

export type { AgentEphemeralDelta, AgentRunEvent, AgentRunSnapshot };
