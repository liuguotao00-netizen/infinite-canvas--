import { z } from "zod";

import { normalizeAgentSuggestions } from "@/features/canvas/lib/canvas-agent-suggestions";
import {
    CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS,
} from "@/shared/constant/canvas";
import {
    AGENT_RUN_STATUSES,
    CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION,
    CANVAS_AGENT_TOOL_CORRECTION_STATUSES,
    CANVAS_AGENT_TOOL_DEFERRED_CODES,
    CANVAS_AGENT_TOOL_OUTCOMES,
    CANVAS_AGENT_TOOL_PENDING_CODES,
    CANVAS_AGENT_WAITING_CALL_STATUSES,
    type CanvasAgentProtocolIssue,
    type CanvasAgentProtocolIssueCode,
} from "@/shared/types/canvas-agent";

export const AGENT_RUN_EVENT_KINDS = [
    "run_status",
    "message_start",
    "message_delta",
    "message_end",
    "reasoning_delta",
    "tool_started",
    "tool_pending",
    "tool_completed",
    "tool_failed",
    "tool_deferred",
    "task_facts",
    "context_usage",
    "thinking_adjusted",
    "model_retry",
    "route_changed",
    "canvas_changed",
    "canvas_undone",
    "compaction",
    "waiting_call",
    "media_batch_progress",
    "memory_updated",
    "run_completed",
    "run_failed",
    "run_cancelled",
] as const;

const AGENT_RUN_EVENT_KIND_SET = new Set<string>(AGENT_RUN_EVENT_KINDS);
const TOOL_DEFERRED_CODE_SET = new Set<string>(CANVAS_AGENT_TOOL_DEFERRED_CODES);
const ERROR_CLASSES = [
    "invalid_arguments", "state_conflict", "permission_violation", "upstream_failure", "admission_failure",
    "context_budget_exceeded", "timeout", "cancelled", "internal", "unknown",
] as const;
const TOOL_FAILED_REQUIRED_ACTIONS = [
    "fix_arguments", "reread_canvas", "retry", "ask_user", "report_to_user", "review",
] as const;
const TOOL_DEFERRED_REQUIRED_ACTIONS = [...TOOL_FAILED_REQUIRED_ACTIONS, "resend"] as const;
const MODEL_INPUT_SOURCES = ["gateway_estimate", "provider_input"] as const;
const MODEL_INPUT_INVALIDATED_REASONS = ["compacted", "retry", "route_changed", "cancelled", "submission_failed"] as const;
const SESSION_INVALIDATED_REASONS = ["compacted", "cancelled"] as const;

type ParseContext = { sequence?: number; kind: string; toolCallId?: string; toolName?: string };

const isRecord = (value: unknown): value is Record<string, unknown> =>
    Boolean(value) && typeof value === "object" && !Array.isArray(value);
const isNonEmptyString = (value: unknown): value is string =>
    typeof value === "string" && value.trim().length > 0;

// 通用 Zod v4 基础原语，复用以保持协议字段约束一致。
const nonEmptyString = z.string().refine((value) => value.trim().length > 0, "必须是非空字符串");
const sha256HexString = z.string().regex(/^[a-f\d]{64}$/iu, "必须是 64 位十六进制快照哈希");
const nonNegativeInt = z.int().min(0);
const positiveInt = z.int().min(1);
const jsonRecord = z.record(z.string(), z.unknown());
const optStr = z.string().optional();
const optBool = z.boolean().optional();
const optNum = z.number().optional();
const optNonNegInt = nonNegativeInt.optional();
const optRecord = jsonRecord.optional();
const waitKindEnum = z.enum(["approval", "form", "media", "media_batch"]);
const correctionStatusEnum = z.enum(CANVAS_AGENT_TOOL_CORRECTION_STATUSES);

/** 单步画布 CAS 撤销回执严格校验 Schema（expectedSnapshotHash 必须为 64 位十六进制 SHA-256）。 */
const canvasUndoReceiptSchema = z.strictObject({
    runId: nonEmptyString,
    canvasId: nonEmptyString,
    stepId: nonEmptyString,
    expectedSnapshotHash: sha256HexString,
});

/** 单步画布撤销接口（POST /api/v1/agent/runs/:id/undo）响应严格 Schema。 */
export const undoAgentCanvasStepResponseSchema = z.strictObject({
    accepted: z.boolean(),
    canvasId: nonEmptyString,
    stepId: nonEmptyString,
    snapshotHash: sha256HexString,
    revision: nonNegativeInt,
});

export const agentRunStatusSchema = z.enum(AGENT_RUN_STATUSES);

const mediaPreferenceSchema = z.object({
    logicalModelId: optStr,
    channelId: optStr,
    modelKey: optStr,
    size: optStr,
    quality: optStr,
    vquality: optStr,
    seconds: optNum,
    generateAudio: optBool,
    voice: optStr,
    instructions: optStr,
    audioFormat: optStr,
    audioSpeed: optStr,
});

export const agentModelSelectionSchema = z.object({
    media: z.record(z.string(), mediaPreferenceSchema).optional(),
    logicalModelId: optStr,
    channelId: optStr,
    modelKey: optStr,
    textModel: optStr,
    textChannelId: optStr,
});

const toolBaseShape = {
    callId: nonEmptyString,
    name: nonEmptyString,
    groupId: optStr,
    attempt: positiveInt.optional(),
    maxAttempts: positiveInt.optional(),
};

function checkAttemptBounds(
    data: { attempt?: number; maxAttempts?: number; correctionStatus?: string },
    ctx: z.RefinementCtx,
    kind: string,
) {
    // 后端在连续错满 maxAttempts 批后的下一次失败（如 attempt=4, maxAttempts=3）会标为 exhausted 终止自动纠偏；
    // 仅 exhausted 终态允许 attempt > maxAttempts，其余状态一律要求 attempt <= maxAttempts。
    if (
        data.attempt !== undefined &&
        data.maxAttempts !== undefined &&
        data.attempt > data.maxAttempts &&
        data.correctionStatus !== "exhausted"
    ) {
        ctx.addIssue({ code: "custom", path: ["attempt"], message: `${kind} 的 attempt 不能大于 maxAttempts` });
    }
}

const deliverySchema = z.strictObject({
    draft: z.strictObject({ nodeId: optStr, revision: optNonNegInt, submitted: z.boolean() }).optional(),
    submission: z.strictObject({ submitted: z.boolean(), taskId: optStr, known: optBool }).optional(),
    generation: z.strictObject({ status: nonEmptyString, taskId: optStr }).optional(),
    materialization: z.strictObject({
        expected: nonNegativeInt,
        materialized: nonNegativeInt,
        failedOutputIndexes: z.array(nonNegativeInt).optional(),
    }).superRefine((value, ctx) => {
        if (value.materialized > value.expected) {
            ctx.addIssue({ code: "custom", path: ["materialized"], message: "materialized 不能大于 expected" });
        }
    }).optional(),
    writeback: z.strictObject({ state: z.enum(["pending", "committed", "failed"]), nodeId: optStr, taskId: optStr }).optional(),
    billing: z.strictObject({ state: z.enum(["none", "reserved", "settled", "refunded", "pending_review"]) }).optional(),
});

export const toolStartedPayloadSchema = z.strictObject({
    ...toolBaseShape,
    arguments: optRecord,
    summary: optStr,
}).superRefine((value, ctx) => checkAttemptBounds(value, ctx, "tool_started"));

export const toolPendingPayloadSchema = z.strictObject({
    ...toolBaseShape,
    code: z.enum(CANVAS_AGENT_TOOL_PENDING_CODES),
    summary: optStr,
    waitingCallId: optStr,
    approvalId: optStr,
    intentId: optStr,
    formId: optStr,
    formVersion: optNonNegInt,
    taskId: optStr,
    batchId: optStr,
    kind: waitKindEnum.optional(),
    diagnosticId: optStr,
}).superRefine((value, ctx) => {
    checkAttemptBounds(value, ctx, "tool_pending");
    if (value.code === "waiting_approval" && !isNonEmptyString(value.approvalId) && !isNonEmptyString(value.waitingCallId) && !isNonEmptyString(value.formId)) {
        ctx.addIssue({ code: "custom", message: "tool_pending(waiting_approval) 必须携带 approvalId/waitingCallId/formId" });
    }
    if (value.code === "waiting_input" && !isNonEmptyString(value.waitingCallId) && !isNonEmptyString(value.formId)) {
        ctx.addIssue({ code: "custom", message: "tool_pending(waiting_input) 必须携带 waitingCallId/formId" });
    }
});

export const toolCompletedPayloadSchema = z.strictObject({
    ...toolBaseShape,
    outcome: z.enum(CANVAS_AGENT_TOOL_OUTCOMES),
    result: jsonRecord,
    summary: optStr,
    code: optStr,
    nodeId: optStr,
    nodeIds: z.array(z.string()).optional(),
    taskId: optStr,
    approvalId: optStr,
    waitingCallId: optStr,
    diagnosticId: optStr,
    taskFacts: optRecord,
    billing: optRecord,
    revision: optNonNegInt,
    mutationId: optStr,
    correctionStatus: correctionStatusEnum.optional(),
    delivery: deliverySchema.optional(),
    undo: canvasUndoReceiptSchema.optional(),
    undoStatus: z.enum(["applied", "undone"]).optional(),
}).superRefine((value, ctx) => {
    checkAttemptBounds(value, ctx, "tool_completed");
    const { result, outcome, delivery } = value;
    if (result.code === "waiting_approval" || result.code === "waiting_input" || result.ok === false) {
        ctx.addIssue({ code: "custom", message: "tool_completed 不得携带等待或失败结果，请使用 tool_pending/tool_failed" });
        return;
    }
    const nodeId = isNonEmptyString(value.nodeId) ? value.nodeId : isNonEmptyString(result.nodeId) ? result.nodeId : "";
    const taskId = isNonEmptyString(value.taskId) ? value.taskId : isNonEmptyString(result.taskId) ? result.taskId : "";
    const materializedEvidence =
        isNonEmptyString(result.assetId) || isNonEmptyString(result.storageKey) || (result.content !== undefined && result.content !== null);
    if (outcome === "draft_created") {
        if (!nodeId) ctx.addIssue({ code: "custom", message: "tool_completed(draft_created) 必须携带草稿节点 nodeId" });
        if (delivery?.draft?.submitted === true || delivery?.submission?.submitted === true) {
            ctx.addIssue({ code: "custom", message: "draft_created 不能声明 submitted=true，不得伪造任务提交" });
        }
    }
    if (outcome === "submitted") {
        if (!taskId) ctx.addIssue({ code: "custom", message: "tool_completed(submitted) 必须携带真实 taskId" });
        if (delivery?.submission?.submitted === false || delivery?.submission?.known === false) {
            ctx.addIssue({ code: "custom", message: "tool_completed(submitted) 与 delivery.submission 矛盾" });
        }
    }
    if (outcome === "materialized" && !nodeId && !(value.nodeIds?.length) && !delivery?.materialization && !materializedEvidence) {
        ctx.addIssue({ code: "custom", message: "tool_completed(materialized) 必须携带节点、资产或物化索引事实" });
    }
});

export const toolFailedPayloadSchema = z.strictObject({
    ...toolBaseShape,
    code: nonEmptyString,
    message: optStr,
    reason: optStr,
    taskSubmitted: optBool,
    errorClass: z.enum(ERROR_CLASSES),
    errorClassLabel: nonEmptyString,
    retryable: z.boolean(),
    requiredAction: z.enum(TOOL_FAILED_REQUIRED_ACTIONS),
    field: optStr,
    issue: optStr,
    expected: optStr,
    guidance: optStr,
    exampleArguments: optRecord,
    diagnosticId: optStr,
    correctionStatus: correctionStatusEnum.optional(),
    result: optRecord,
}).superRefine((value, ctx) => {
    checkAttemptBounds(value, ctx, "tool_failed");
    if (TOOL_DEFERRED_CODE_SET.has(value.code) || value.code === "waiting_approval" || value.code === "waiting_input") {
        ctx.addIssue({ code: "custom", path: ["code"], message: "审批等待、拒绝、过期、失权或未执行不得作为 tool_failed" });
    }
});

export const toolDeferredPayloadSchema = z.strictObject({
    ...toolBaseShape,
    code: z.enum(CANVAS_AGENT_TOOL_DEFERRED_CODES),
    reason: optStr,
    message: optStr,
    requiredAction: z.enum(TOOL_DEFERRED_REQUIRED_ACTIONS).optional(),
    waitingCallId: optStr,
    approvalId: optStr,
    intentId: optStr,
    userTaskId: optStr,
    completedActions: z.array(z.strictObject({ callId: nonEmptyString, name: nonEmptyString, outcome: optStr, summary: optStr })).optional(),
    result: optRecord,
}).superRefine((value, ctx) => {
    checkAttemptBounds(value, ctx, "tool_deferred");
    if (value.code === "approval_deferred" && value.requiredAction !== "resend") {
        ctx.addIssue({ code: "custom", path: ["requiredAction"], message: "approval_deferred 必须携带 requiredAction=resend" });
    }
    if (value.code === "superseded_by_node" && !isNonEmptyString(value.userTaskId)) {
        ctx.addIssue({ code: "custom", path: ["userTaskId"], message: "superseded_by_node 必须携带 userTaskId" });
    }
});

export const waitingCallPayloadSchema = z.strictObject({
    waitingCallId: nonEmptyString,
    runtime: nonEmptyString,
    kind: waitKindEnum.optional(),
    callId: nonEmptyString,
    tool: optStr,
    formId: nonEmptyString,
    formVersion: nonNegativeInt,
    taskId: optStr,
    batchId: optStr,
    status: z.enum(CANVAS_AGENT_WAITING_CALL_STATUSES),
});

const mediaBatchModeEnum = z.enum(["image", "video", "audio"]);
const mediaBatchPhaseEnum = z.enum(["approval", "canary", "canary_done", "running", "done"]);
const mediaBatchItemStatusEnum = z.enum(["pending", "submitted", "succeeded", "failed", "cancelled"]);

const mediaBatchItemSchema = z.strictObject({
    index: nonNegativeInt,
    nodeId: z.string(),
    title: optStr,
    status: mediaBatchItemStatusEnum,
    error: optStr,
    attempts: optNonNegInt,
});

/** 批量媒体生成进度载荷 Schema（严格对齐后端 dto.MediaBatchProgressPayload，支持全量与按 index 增量 delta 更新）。 */
const mediaBatchProgressPayloadSchema = z.strictObject({
    batchId: nonEmptyString,
    mode: mediaBatchModeEnum,
    phase: mediaBatchPhaseEnum,
    concurrency: nonNegativeInt,
    total: nonNegativeInt,
    delta: optBool,
    items: z.array(mediaBatchItemSchema),
});

const contextBreakdownEntrySchema = z.strictObject({
    key: z.enum(CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS),
    tokens: nonNegativeInt,
});

const modelInputContextUsageAvailableSchema = z.strictObject({
    schemaVersion: z.literal(1),
    scope: z.literal("model_input"),
    state: z.literal("available"),
    source: z.enum(MODEL_INPUT_SOURCES),
    step: positiveInt,
    attempt: positiveInt,
    tokens: nonNegativeInt,
    contextWindow: positiveInt.optional(),
    maxOutputTokens: positiveInt.optional(),
    inputBudget: positiveInt.optional(),
    breakdown: z.array(contextBreakdownEntrySchema).min(1).max(CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS.length).optional(),
}).superRefine((value, ctx) => {
    if (!value.breakdown) return;
    const seen = new Set<string>();
    let sum = 0;
    for (let i = 0; i < value.breakdown.length; i++) {
        const entry = value.breakdown[i]!;
        if (seen.has(entry.key)) {
            ctx.addIssue({ code: "custom", path: ["breakdown", i, "key"], message: "breakdown 分类键重复" });
            return;
        }
        seen.add(entry.key);
        sum += entry.tokens;
    }
    if (sum !== value.tokens) {
        ctx.addIssue({ code: "custom", path: ["breakdown"], message: "breakdown 合计必须等于 tokens" });
    }
});

const modelInputContextUsageInvalidatedSchema = z.strictObject({
    schemaVersion: z.literal(1),
    scope: z.literal("model_input"),
    state: z.literal("invalidated"),
    step: positiveInt,
    attempt: positiveInt,
    reason: z.enum(MODEL_INPUT_INVALIDATED_REASONS),
});

const sessionContextUsageAvailableSchema = z.strictObject({
    schemaVersion: z.literal(1),
    scope: z.literal("session"),
    state: z.literal("available"),
    source: z.literal("pi_estimate"),
    tokens: nonNegativeInt,
    contextWindow: positiveInt.optional(),
});

const sessionContextUsageInvalidatedSchema = z.strictObject({
    schemaVersion: z.literal(1),
    scope: z.literal("session"),
    state: z.literal("invalidated"),
    reason: z.enum(SESSION_INVALIDATED_REASONS),
});

/** 双范围 context_usage 载荷 Zod 判别联合：未知字段直接由 strictObject 产出 unrecognized_keys。 */
const contextUsagePayloadSchema = z.discriminatedUnion("scope", [
    z.discriminatedUnion("state", [modelInputContextUsageAvailableSchema, modelInputContextUsageInvalidatedSchema]),
    z.discriminatedUnion("state", [sessionContextUsageAvailableSchema, sessionContextUsageInvalidatedSchema]),
]);

const runStatusPayloadSchema = z.strictObject({
    status: agentRunStatusSchema,
    revision: nonNegativeInt,
    errorCode: optStr,
    error: optStr,
});
const messageStartPayloadSchema = z.strictObject({ messageId: nonEmptyString, role: optStr });
const messageDeltaPayloadSchema = z.strictObject({ messageId: z.string(), delta: nonEmptyString });
const messageEndPayloadSchema = z.strictObject({ messageId: nonEmptyString, text: optStr, reasoning: optStr });
const thinkingAdjustedPayloadSchema = z.strictObject({ from: nonEmptyString, to: nonEmptyString, reason: optStr, attempt: optNonNegInt });
const modelRetryPayloadSchema = z.strictObject({
    attempt: nonNegativeInt,
    step: nonNegativeInt,
    messageId: optStr,
    errorCode: optStr,
    message: optStr,
    routeId: optStr,
    thinkingLevel: optStr,
    boostOutputBudget: optBool,
    discardTextRunes: optNonNegInt,
    discardReasoningRunes: optNonNegInt,
});
const routeChangedPayloadSchema = z.strictObject({ fromRouteId: optStr, toRouteId: nonEmptyString, step: optNonNegInt });
export const canvasChangedPayloadSchema = z.strictObject({
    revision: nonNegativeInt,
    baseRevision: optNonNegInt,
    mutationId: optStr,
    nodeIds: z.array(z.string()).optional(),
    projectId: optStr,
    source: optStr,
    operations: z.array(z.unknown()).optional(),
    undo: canvasUndoReceiptSchema.optional(),
});
export const canvasUndonePayloadSchema = z.strictObject({
    canvasId: nonEmptyString,
    stepId: nonEmptyString,
    snapshotHash: sha256HexString,
    revision: optNonNegInt,
    reason: optStr,
});
const compactionPayloadSchema = z.strictObject({
    type: optStr,
    reason: optStr,
    aborted: optBool,
    errorMessage: optStr,
    factsPreserved: optBool,
    checkpointHash: optStr,
    checkpointVersion: optNonNegInt,
    compactionFailed: optBool,
});
const taskFactsPayloadSchema = jsonRecord;
const memoryUpdatedPayloadSchema = z.strictObject({
    revisionId: nonEmptyString,
    status: nonEmptyString,
    summary: optStr,
    changes: z.array(z.strictObject({ kind: nonEmptyString, id: z.string(), section: z.string(), before: optStr, after: optStr })).optional(),
    charCount: optNonNegInt,
    capacity: optNonNegInt,
    revision: optNonNegInt,
});
const normalizedSuggestionsSchema = z.unknown().transform((value) => normalizeAgentSuggestions(value)).optional();

const runCompletedPayloadSchema = z.strictObject({
    text: optStr,
    state: optStr,
    suggestions: normalizedSuggestionsSchema,
});
const runErrorPayloadSchema = z.strictObject({ code: nonEmptyString, error: optStr });

function makeEventEnvelopeSchema<K extends (typeof AGENT_RUN_EVENT_KINDS)[number], P extends z.ZodType>(kind: K, payload: P) {
    return z.strictObject({
        runId: nonEmptyString,
        sequence: positiveInt,
        kind: z.literal(kind),
        payload,
        createdAt: optStr,
    });
}

/** 持久化 Agent Run 事件单一权威判别联合 Schema。 */
const agentRunEventSchema = z.discriminatedUnion("kind", [
    makeEventEnvelopeSchema("run_status", runStatusPayloadSchema),
    makeEventEnvelopeSchema("message_start", messageStartPayloadSchema),
    makeEventEnvelopeSchema("message_delta", messageDeltaPayloadSchema),
    makeEventEnvelopeSchema("message_end", messageEndPayloadSchema),
    makeEventEnvelopeSchema("reasoning_delta", messageDeltaPayloadSchema),
    makeEventEnvelopeSchema("tool_started", toolStartedPayloadSchema),
    makeEventEnvelopeSchema("tool_pending", toolPendingPayloadSchema),
    makeEventEnvelopeSchema("tool_completed", toolCompletedPayloadSchema),
    makeEventEnvelopeSchema("tool_failed", toolFailedPayloadSchema),
    makeEventEnvelopeSchema("tool_deferred", toolDeferredPayloadSchema),
    makeEventEnvelopeSchema("task_facts", taskFactsPayloadSchema),
    makeEventEnvelopeSchema("context_usage", contextUsagePayloadSchema),
    makeEventEnvelopeSchema("thinking_adjusted", thinkingAdjustedPayloadSchema),
    makeEventEnvelopeSchema("model_retry", modelRetryPayloadSchema),
    makeEventEnvelopeSchema("route_changed", routeChangedPayloadSchema),
    makeEventEnvelopeSchema("canvas_changed", canvasChangedPayloadSchema),
    makeEventEnvelopeSchema("canvas_undone", canvasUndonePayloadSchema),
    makeEventEnvelopeSchema("compaction", compactionPayloadSchema),
    makeEventEnvelopeSchema("waiting_call", waitingCallPayloadSchema),
    makeEventEnvelopeSchema("media_batch_progress", mediaBatchProgressPayloadSchema),
    makeEventEnvelopeSchema("memory_updated", memoryUpdatedPayloadSchema),
    makeEventEnvelopeSchema("run_completed", runCompletedPayloadSchema),
    makeEventEnvelopeSchema("run_failed", runErrorPayloadSchema),
    makeEventEnvelopeSchema("run_cancelled", runErrorPayloadSchema),
]);

/** SSE event: agent_delta 临时流式增量 Schema（不落 PG、不推进游标）。 */
const ephemeralDeltaSchema = z.strictObject({
    runId: nonEmptyString,
    messageId: nonEmptyString,
    kind: z.enum(["text", "reasoning"]),
    delta: z.string(),
});

const projectionToolEntrySchema = z.discriminatedUnion("kind", [
    z.strictObject({ kind: z.literal("tool_pending"), payload: toolPendingPayloadSchema }),
    z.strictObject({ kind: z.literal("tool_completed"), payload: toolCompletedPayloadSchema }),
    z.strictObject({ kind: z.literal("tool_failed"), payload: toolFailedPayloadSchema }),
    z.strictObject({ kind: z.literal("tool_deferred"), payload: toolDeferredPayloadSchema }),
]);

const projectionContextUsageEntrySchema = z.strictObject({
    sequence: positiveInt,
    payload: contextUsagePayloadSchema,
});

/** 完整结构化快照投影 Schema：与事件水位同版本校验，清零 z.unknown() 空壳。 */
const agentRunSnapshotProjectionSchema = z.strictObject({
    version: z.literal(CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION),
    eventWatermark: nonNegativeInt,
    tools: z.array(projectionToolEntrySchema),
    waitingCall: waitingCallPayloadSchema.nullable().optional().transform((value) => value ?? null),
    mediaBatch: mediaBatchProgressPayloadSchema.nullable().optional(),
    contextUsage: z.array(projectionContextUsageEntrySchema),
}).superRefine((value, ctx) => {
    const seenScopes = new Set<string>();
    for (let i = 0; i < value.contextUsage.length; i++) {
        const scope = value.contextUsage[i]!.payload.scope;
        if (seenScopes.has(scope)) {
            ctx.addIssue({
                code: "custom",
                path: ["contextUsage", i, "payload", "scope"],
                message: `snapshot.projection.contextUsage 范围 ${scope} 重复`,
            });
            return;
        }
        seenScopes.add(scope);
    }
});

/** Run 权威快照单一权威 Schema。 */
const agentRunSnapshotSchema = z.strictObject({
    id: nonEmptyString,
    projectId: z.string(),
    conversationId: z.string(),
    status: agentRunStatusSchema,
    revision: nonNegativeInt,
    latestEventSeq: nonNegativeInt,
    modelSelection: agentModelSelectionSchema.nullable().optional(),
    thinkingLevel: optStr,
    agentTurnId: optStr,
    maxCredits: optNum,
    maxSteps: optNum,
    maxGenerationTasks: optNum,
    maxVideoSeconds: optNum,
    budgetExpiresAt: z.string().nullable().optional(),
    activeTaskId: optStr,
    errorCode: optStr,
    error: optStr,
    createdAt: optStr,
    updatedAt: optStr,
    completedAt: z.string().nullable().optional(),
    projection: agentRunSnapshotProjectionSchema.nullable().optional(),
    finalText: optStr,
    suggestions: normalizedSuggestionsSchema,
}).superRefine((data, ctx) => {
    const projection = data.projection;
    if (!projection) return;
    if (projection.eventWatermark !== data.latestEventSeq) {
        ctx.addIssue({
            code: "custom",
            path: ["projection", "eventWatermark"],
            message: "快照投影水位与 latestEventSeq 不一致，待核对",
            params: { protocolCode: "projection_version_mismatch" },
        });
        return;
    }
    for (let i = 0; i < projection.contextUsage.length; i++) {
        if (projection.contextUsage[i]!.sequence > data.latestEventSeq) {
            ctx.addIssue({
                code: "custom",
                path: ["projection", "contextUsage", i, "sequence"],
                message: `snapshot.projection.contextUsage[${i}].sequence 必须在投影水位内`,
            });
            return;
        }
    }
});

export type AgentRunEvent = z.infer<typeof agentRunEventSchema>;
export type AgentRunSnapshot = z.infer<typeof agentRunSnapshotSchema>;
export type AgentEphemeralDelta = z.infer<typeof ephemeralDeltaSchema>;

type AgentRunEventParseResult =
    | { ok: true; event: AgentRunEvent }
    | { ok: false; issue: CanvasAgentProtocolIssue };

type AgentRunSnapshotParseResult =
    | { ok: true; snapshot: AgentRunSnapshot }
    | { ok: false; issue: CanvasAgentProtocolIssue };

type AgentEphemeralDeltaParseResult =
    | { ok: true; delta: AgentEphemeralDelta }
    | { ok: false; issue: CanvasAgentProtocolIssue };

function makeIssue(ctx: ParseContext, code: CanvasAgentProtocolIssueCode, message: string): CanvasAgentProtocolIssue {
    return {
        code,
        message,
        ...(ctx.sequence !== undefined ? { sequence: ctx.sequence } : {}),
        kind: ctx.kind,
        ...(ctx.toolCallId ? { toolCallId: ctx.toolCallId } : {}),
        ...(ctx.toolName ? { toolName: ctx.toolName } : {}),
    };
}

/** 递归查找 Zod v4 错误树中的未知键问题（穿透 union/discriminatedUnion 子错误）。 */
function findUnrecognizedKeysIssue(issues: readonly z.core.$ZodIssue[]): z.core.$ZodIssueUnrecognizedKeys | undefined {
    for (const issue of issues) {
        if (issue.code === "unrecognized_keys") return issue;
        if (issue.code === "invalid_union" && Array.isArray(issue.errors)) {
            for (const branch of issue.errors) {
                const nested = findUnrecognizedKeysIssue(branch);
                if (nested) return nested;
            }
        }
    }
    return undefined;
}

/** 将 Zod v4 校验错误收敛为统一协议问题：完全基于结构化 issue.code/path/params，零字符串猜测。 */
function issueFromZodError(error: z.ZodError, ctx: ParseContext, defaultCode: CanvasAgentProtocolIssueCode): CanvasAgentProtocolIssue {
    const unknownKey = findUnrecognizedKeysIssue(error.issues);
    if (unknownKey) {
        const prefix = unknownKey.path.length ? `${ctx.kind}.${unknownKey.path.join(".")}` : ctx.kind;
        return makeIssue(ctx, "unknown_field", `${prefix} 载荷包含未知字段：${unknownKey.keys.join("、")}`);
    }
    const versionMismatch = error.issues.find(
        (item) =>
            (item.code === "custom" && item.params?.protocolCode === "projection_version_mismatch") ||
            (item.path.length === 2 && item.path[0] === "projection" && item.path[1] === "version"),
    );
    if (versionMismatch) {
        return makeIssue(ctx, "projection_version_mismatch", versionMismatch.message || "快照投影版本或水位不受支持");
    }
    const first = error.issues[0];
    const resolvedCode: CanvasAgentProtocolIssueCode =
        defaultCode === "invalid_snapshot" && first && first.path[0] === "projection" ? "invalid_event" : defaultCode;
    const target = first && first.path.length ? `${ctx.kind}.${first.path.join(".")}` : ctx.kind;
    return makeIssue(ctx, resolvedCode, first ? `${target}：${first.message}` : `${ctx.kind} 载荷不符合协议契约`);
}

function withToolContext(ctx: ParseContext, rawPayload: unknown): ParseContext {
    if (!isRecord(rawPayload)) return ctx;
    return {
        ...ctx,
        ...(isNonEmptyString(rawPayload.callId) ? { toolCallId: rawPayload.callId } : {}),
        ...(isNonEmptyString(rawPayload.name) ? { toolName: rawPayload.name } : {}),
    };
}

/** 严格解析一条持久化 Agent Run 事件；未知 kind、旧协议形态、未知字段或损坏字段均返回待核对问题。 */
export function parseAgentRunEvent(raw: unknown): AgentRunEventParseResult {
    if (!isRecord(raw)) return { ok: false, issue: makeIssue({ kind: "" }, "invalid_event", "事件必须是 JSON 对象") };
    const sequence = typeof raw.sequence === "number" && Number.isSafeInteger(raw.sequence) && raw.sequence >= 1 ? raw.sequence : undefined;
    const kind = typeof raw.kind === "string" ? raw.kind : "";
    const ctx = withToolContext({ ...(sequence !== undefined ? { sequence } : {}), kind }, raw.payload);

    if (isNonEmptyString(raw.runId) && sequence !== undefined && isNonEmptyString(kind) && !AGENT_RUN_EVENT_KIND_SET.has(kind)) {
        return { ok: false, issue: makeIssue(ctx, "unknown_event", `收到未知事件类型：${kind}`) };
    }

    const parsed = agentRunEventSchema.safeParse(raw);
    if (!parsed.success) {
        return { ok: false, issue: issueFromZodError(parsed.error, ctx, "invalid_event") };
    }
    return { ok: true, event: parsed.data };
}

/** 严格解析一条非持久化临时流式增量（SSE event: agent_delta）。 */
export function parseAgentEphemeralDelta(raw: unknown): AgentEphemeralDeltaParseResult {
    const ctx: ParseContext = { kind: "agent_delta" };
    if (!isRecord(raw)) return { ok: false, issue: makeIssue(ctx, "invalid_event", "agent_delta 必须是 JSON 对象") };
    const parsed = ephemeralDeltaSchema.safeParse(raw);
    if (!parsed.success) return { ok: false, issue: issueFromZodError(parsed.error, ctx, "invalid_event") };
    return { ok: true, delta: parsed.data };
}

/** 严格解析 Run 快照；投影必须带受支持版本且水位等于 latestEventSeq。 */
export function parseAgentRunSnapshot(raw: unknown): AgentRunSnapshotParseResult {
    const fallbackCtx: ParseContext = { kind: "run_snapshot" };
    if (!isRecord(raw)) return { ok: false, issue: makeIssue(fallbackCtx, "invalid_snapshot", "快照必须是 JSON 对象") };
    const parsed = agentRunSnapshotSchema.safeParse(raw);
    if (!parsed.success) {
        return { ok: false, issue: issueFromZodError(parsed.error, fallbackCtx, "invalid_snapshot") };
    }
    const snapshot: AgentRunSnapshot =
        parsed.data.status === "completed" ? parsed.data : { ...parsed.data, suggestions: undefined };
    return { ok: true, snapshot };
}
