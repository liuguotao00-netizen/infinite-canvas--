import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import { projectCanvasAgentToolReceipt } from "@/features/canvas/lib/canvas-agent-tool-detail";
import type {
    ApiCanvasAgentContextUsageState,
    CanvasAgentMemoryUpdate,
    CanvasAgentToolEvent,
    CanvasAgentWaitingCall,
    CanvasAssistantActivitySegment,
    CanvasAssistantMessage,
    ContextUsagePayload,
    ModelInputContextUsage,
    SessionContextUsage,
    StoredContextUsageRecord,
} from "@/shared/types/canvas";
import type {
    CanvasAgentMediaBatchProgress,
    CanvasAgentProtocolIssue,
} from "@/shared/types/canvas-agent";
import type { CanvasUndoReceipt } from "@/shared/types/canvas-assistant-session";
import type {
    AgentRunEvent,
    AgentRunSnapshot,
    AgentRunStatus,
    AgentWaitingCallPayload,
    ToolCompletedPayload,
    ToolDeferredPayload,
    ToolFailedPayload,
    ToolPendingPayload,
} from "@/features/canvas/services/api/agent-run";

import { extractCanvasUndoReceipt } from "../agent-canvas-undo";
import { upsertToolEvent } from "../canvas-activity";

const EPHEMERAL_REASONING_PREFIX = "ephemeral-reasoning-";

export function ephemeralReasoningSegmentId(messageId: string): string {
    return `${EPHEMERAL_REASONING_PREFIX}${messageId}`;
}

/** 单个服务端 Agent Run 对应的前端归约消息状态。 */
export type ServerRunMessageState = {
    suggestions?: string[];
    /** 对外实时展示正文（已持久化正文 + 按 messageId 隔离的临时流式缓冲）。 */
    text: string;
    /** 已通过持久化检查点（message_end / message_delta / finalText）确认的正文基线。 */
    committedText: string;
    /** 按 messageId 幂等归约的已提交正文段列表，与临时流式缓冲物理隔离。 */
    committedSegments: Array<{ id: string; text: string }>;
    /** 当前 Run 的批量媒体生成进度快照。 */
    mediaBatch?: CanvasAgentMediaBatchProgress;
    /** 按 messageId 隔离的非持久化临时流式文本缓冲（来自 event: agent_delta）。 */
    ephemeralText: Record<string, string>;
    /** 临时流式文本 messageId 到达顺序，保证多消息合并顺序稳定。 */
    ephemeralTextOrder: string[];
    /** 按 messageId 隔离的非持久化临时流式思考缓冲（来自 event: agent_delta）。 */
    ephemeralReasoning: Record<string, string>;
    status: NonNullable<CanvasAssistantMessage["status"]>;
    activity?: string;
    diagnosticId?: string;
    toolEvents: CanvasAgentToolEvent[];
    activityTimeline: CanvasAssistantActivitySegment[];
    memoryUpdates: CanvasAgentMemoryUpdate[];
    contextUsage?: ApiCanvasAgentContextUsageState;
    runId?: string;
    lastEventSeq: number;
    runStatus?: AgentRunStatus;
    thinkingLevel?: string;
    errorCode?: string;
    error?: string;
    terminal: boolean;
    /** 已观察但尚未消费至水位的终态快照；只有连续事件补齐后才收尾一次。 */
    pendingTerminal?: Pick<AgentRunSnapshot, "status" | "errorCode" | "error" | "latestEventSeq" | "finalText" | "suggestions">;
    /** 仅记录快照已覆盖的工具事实；连续事件仍按首次出现定位。 */
    toolFactWatermarks?: ReadonlyMap<string, number>;
    waitingCallSequence?: number;
    streamProgress: NonNullable<CanvasAssistantMessage["streamProgress"]>;
    waitingCall?: CanvasAgentWaitingCall;
    waitingKind?: "approval" | "form" | "media" | "media_batch";
    protocolIssues: CanvasAgentProtocolIssue[];
    pendingEvents: AgentRunEvent[];
    sequenceGap?: { expected: number; received: number };
    snapshotWatermark?: number;
};

/** 由已提交正文段列表重算权威 committedText，并联动刷新实时展示 text。 */
function syncCommittedText(state: ServerRunMessageState) {
    state.committedText = state.committedSegments.map((segment) => segment.text).join("");
    syncDisplayText(state);
}

/** 按 messageId 幂等原地更新或追加已提交正文段（绝不双拼）。 */
export function upsertCommittedSegment(state: ServerRunMessageState, id: string, text: string) {
    const segId = id.trim() || "__message__";
    const existingIndex = state.committedSegments.findIndex((segment) => segment.id === segId);
    if (existingIndex >= 0) {
        state.committedSegments[existingIndex] = { id: segId, text };
    } else if (text) {
        state.committedSegments.push({ id: segId, text });
    }
    syncCommittedText(state);
}

/** 归约持久化 message_delta 增量到对应 messageId 正文段。 */
export function appendCommittedDelta(state: ServerRunMessageState, id: string, delta: string) {
    if (!delta) return;
    const segId = id.trim() || "__stream__";
    const existingIndex = state.committedSegments.findIndex((segment) => segment.id === segId);
    if (existingIndex >= 0) {
        state.committedSegments[existingIndex] = {
            id: segId,
            text: state.committedSegments[existingIndex]!.text + delta,
        };
    } else {
        state.committedSegments.push({ id: segId, text: delta });
    }
    syncCommittedText(state);
}

/** 从已提交正文段尾部按 Unicode 码点撤回指定长度文本（用于 model_retry 撤回已持久化增量）。 */
export function trimCommittedTrailingRunes(state: ServerRunMessageState, count: number) {
    if (count <= 0 || state.committedSegments.length === 0) return;
    let remaining = count;
    for (let i = state.committedSegments.length - 1; i >= 0 && remaining > 0; i -= 1) {
        const seg = state.committedSegments[i]!;
        const chars = Array.from(seg.text);
        if (remaining >= chars.length) {
            remaining -= chars.length;
            state.committedSegments.splice(i, 1);
        } else {
            state.committedSegments[i] = {
                id: seg.id,
                text: chars.slice(0, chars.length - remaining).join(""),
            };
            remaining = 0;
        }
    }
    syncCommittedText(state);
}

/** 按持久化基线 + 临时流式缓冲重新计算实时展示正文，确保唯一事实源。 */
export function syncDisplayText(state: ServerRunMessageState) {
    if (state.ephemeralTextOrder.length === 0) {
        state.text = state.committedText;
        return;
    }
    let suffix = "";
    for (const id of state.ephemeralTextOrder) {
        suffix += state.ephemeralText[id] || "";
    }
    state.text = state.committedText + suffix;
}

/** 原子移除指定 messageId 的临时文本缓冲。 */
export function clearEphemeralTextForMessage(state: ServerRunMessageState, messageId: string) {
    if (messageId in state.ephemeralText) {
        delete state.ephemeralText[messageId];
    }
    if (state.ephemeralTextOrder.includes(messageId)) {
        state.ephemeralTextOrder = state.ephemeralTextOrder.filter((id) => id !== messageId);
    }
    syncDisplayText(state);
}

/** 原子移除指定 messageId 的临时思考缓冲及其时间线临时段。 */
export function clearEphemeralReasoningForMessage(state: ServerRunMessageState, messageId: string) {
    if (messageId in state.ephemeralReasoning) {
        delete state.ephemeralReasoning[messageId];
    }
    const targetId = ephemeralReasoningSegmentId(messageId);
    if (state.activityTimeline.some((seg) => seg.kind === "reasoning" && seg.id === targetId)) {
        state.activityTimeline = state.activityTimeline.filter((seg) => !(seg.kind === "reasoning" && seg.id === targetId));
    }
}

/** 原子清空指定 messageId 的临时文本与思考缓冲（用于 model_retry / message_start 重置）。 */
export function clearEphemeralForMessage(state: ServerRunMessageState, messageId: string) {
    clearEphemeralTextForMessage(state, messageId);
    clearEphemeralReasoningForMessage(state, messageId);
}

/** 清空全部未提交的临时流式缓冲（用于无 messageId 的 model_retry 或 Run 终态收敛）。 */
export function clearAllEphemeral(state: ServerRunMessageState) {
    state.ephemeralText = {};
    state.ephemeralTextOrder = [];
    state.ephemeralReasoning = {};
    if (state.activityTimeline.some((seg) => seg.kind === "reasoning" && seg.id.startsWith(EPHEMERAL_REASONING_PREFIX))) {
        state.activityTimeline = state.activityTimeline.filter(
            (seg) => !(seg.kind === "reasoning" && seg.id.startsWith(EPHEMERAL_REASONING_PREFIX)),
        );
    }
    syncDisplayText(state);
}

function cloneContextPayload<T extends ContextUsagePayload>(payload: T): T {
    if (payload.scope === "model_input" && payload.state === "available" && payload.breakdown) {
        return { ...payload, breakdown: payload.breakdown.map((entry) => ({ ...entry })) } as T;
    }
    return { ...payload } as T;
}

function cloneContextUsageState(state: ApiCanvasAgentContextUsageState): ApiCanvasAgentContextUsageState {
    return {
        ...(state.modelInput
            ? { modelInput: { sequence: state.modelInput.sequence, payload: cloneContextPayload(state.modelInput.payload) } as StoredContextUsageRecord<ModelInputContextUsage> }
            : {}),
        ...(state.session
            ? { session: { sequence: state.session.sequence, payload: cloneContextPayload(state.session.payload) } as StoredContextUsageRecord<SessionContextUsage> }
            : {}),
    };
}

/** 创建并归一化初始服务端 Run 消息状态，隔离外部可变数组与对象引用。 */
export function createServerRunMessageState(initial?: Partial<ServerRunMessageState>): ServerRunMessageState {
    const initialSegments = initial?.committedSegments?.length
        ? initial.committedSegments.map((segment) => ({ ...segment }))
        : undefined;
    const rawCommitted = initial?.committedText ?? initial?.text ?? "";
    const committedSegments = initialSegments
        ?? (rawCommitted ? [{ id: "__initial__", text: rawCommitted }] : []);
    const committedText = initialSegments
        ? committedSegments.map((segment) => segment.text).join("")
        : rawCommitted;
    const ephemeralText = initial?.ephemeralText ? { ...initial.ephemeralText } : {};
    const ephemeralTextOrder = initial?.ephemeralTextOrder
        ? [...initial.ephemeralTextOrder]
        : Object.keys(ephemeralText);
    const ephemeralReasoning = initial?.ephemeralReasoning ? { ...initial.ephemeralReasoning } : {};
    const state: ServerRunMessageState = {
        text: committedText,
        committedText,
        committedSegments,
        ...(initial?.mediaBatch ? { mediaBatch: { ...initial.mediaBatch, items: initial.mediaBatch.items.map((item) => ({ ...item })) } } : {}),
        ephemeralText,
        ephemeralTextOrder,
        ephemeralReasoning,
        streamProgress: { ...initial?.streamProgress },
        status: initial?.status || "thinking",
        activity: initial?.activity,
        diagnosticId: initial?.diagnosticId,
        toolEvents: initial?.toolEvents ? [...initial.toolEvents] : [],
        activityTimeline: initial?.activityTimeline ? initial.activityTimeline.map((segment) => ({ ...segment })) : [],
        memoryUpdates: initial?.memoryUpdates ? [...initial.memoryUpdates] : [],
        contextUsage: initial?.contextUsage ? cloneContextUsageState(initial.contextUsage) : undefined,
        runId: initial?.runId,
        lastEventSeq: initial?.lastEventSeq || 0,
        runStatus: initial?.runStatus,
        thinkingLevel: initial?.thinkingLevel,
        errorCode: initial?.errorCode,
        error: initial?.error,
        terminal: initial?.terminal || false,
        ...(initial?.pendingTerminal ? { pendingTerminal: { ...initial.pendingTerminal } } : {}),
        waitingCallSequence: initial?.waitingCallSequence,
        waitingCall: initial?.waitingCall,
        waitingKind: initial?.waitingKind,
        protocolIssues: initial?.protocolIssues ? [...initial.protocolIssues] : [],
        pendingEvents: initial?.pendingEvents ? [...initial.pendingEvents] : [],
        sequenceGap: initial?.sequenceGap,
        snapshotWatermark: initial?.snapshotWatermark,
    };
    syncDisplayText(state);
    return state;
}

/** 浅拷贝状态并复制所有可变集合，供纯函数归约安全原地更新副本。 */
export function cloneState(state: ServerRunMessageState): ServerRunMessageState {
    return {
        ...state,
        committedSegments: state.committedSegments.map((segment) => ({ ...segment })),
        ...(state.mediaBatch ? { mediaBatch: { ...state.mediaBatch, items: state.mediaBatch.items.map((item) => ({ ...item })) } } : {}),
        ephemeralText: { ...state.ephemeralText },
        ephemeralTextOrder: [...state.ephemeralTextOrder],
        ephemeralReasoning: { ...state.ephemeralReasoning },
        toolEvents: [...state.toolEvents],
        activityTimeline: state.activityTimeline.map((segment) => ({ ...segment })),
        memoryUpdates: [...state.memoryUpdates],
        contextUsage: state.contextUsage ? cloneContextUsageState(state.contextUsage) : undefined,
        streamProgress: { ...state.streamProgress },
        ...(state.pendingTerminal ? { pendingTerminal: { ...state.pendingTerminal } } : {}),
        protocolIssues: [...state.protocolIssues],
        pendingEvents: [...state.pendingEvents],
    };
}

export function isTerminalToolEvent(event: CanvasAgentToolEvent | undefined): boolean {
    return Boolean(event) && (event!.status === "completed" || event!.status === "failed" || event!.status === "deferred");
}

export function isAgentRunTerminalStatus(status: AgentRunStatus): boolean {
    return status === "completed" || status === "failed" || status === "cancelled";
}

export function findToolEvent(events: CanvasAgentToolEvent[], callId: string): CanvasAgentToolEvent | undefined {
    return events.find((item) => item.id === callId);
}

/** 去重记录协议异常（最多保留最近 20 条）。 */
export function pushProtocolIssue(next: ServerRunMessageState, issue: CanvasAgentProtocolIssue) {
    const duplicate = next.protocolIssues.some(
        (item) =>
            item.code === issue.code &&
            item.sequence === issue.sequence &&
            item.kind === issue.kind &&
            item.toolCallId === issue.toolCallId &&
            item.message === issue.message,
    );
    if (!duplicate) next.protocolIssues = [...next.protocolIssues, issue].slice(-20);
}

/** 把损坏/旧协议/未知字段事件落为待核对：有调用身份时生成非终态待核对卡，绝不覆盖已有真实终态。 */
export function applyProtocolIssue(next: ServerRunMessageState, issue: CanvasAgentProtocolIssue): ServerRunMessageState {
    pushProtocolIssue(next, issue);
    if (!issue.toolCallId) return next;
    const existing = findToolEvent(next.toolEvents, issue.toolCallId);
    if (isTerminalToolEvent(existing)) return next;
    const name = issue.toolName || existing?.name || "unknown_tool";
    const summary =
        issue.code === "unknown_field"
            ? "事件包含未知字段，待核对"
            : issue.code === "terminal_conflict"
                ? "同一调用出现冲突终态，保留首个真实回执并待核对"
                : "事件无法按终态契约解析，待核对";
    const card: CanvasAgentToolEvent = {
        id: issue.toolCallId,
        groupId: existing?.groupId || issue.toolCallId,
        name,
        status: "pending",
        pendingCode: "needs_review",
        protocolIssue: issue.code,
        summary,
        ...(existing?.attempt !== undefined ? { attempt: existing.attempt } : {}),
        ...(existing?.maxAttempts !== undefined ? { maxAttempts: existing.maxAttempts } : {}),
        ...(existing?.arguments ? { arguments: existing.arguments } : {}),
    };
    next.toolEvents = upsertToolEvent(next.toolEvents, card);
    if (!next.terminal) {
        next.status = "waiting";
        next.activity = "部分事件格式异常，已进入待核对";
    }
    return next;
}

function withToolConflict(
    next: ServerRunMessageState,
    existing: CanvasAgentToolEvent,
    incoming: CanvasAgentToolEvent,
    sequence: number,
    kind: string,
) {
    pushProtocolIssue(next, {
        code: "terminal_conflict",
        message: `调用 ${incoming.id} 已存在终态 ${existing.status}，忽略迟到的 ${incoming.status} 事件`,
        sequence,
        kind,
        toolCallId: incoming.id,
        toolName: incoming.name,
    });
}

/** 工具卡合并规则：终态只进不退、重复终态去重、冲突保留首个真实回执、pending/running 不覆盖终态。 */
export function mergeToolCard(
    next: ServerRunMessageState,
    card: CanvasAgentToolEvent,
    sequence: number,
    kind: string,
): ServerRunMessageState {
    const existing = findToolEvent(next.toolEvents, card.id);
    const incomingTerminal = isTerminalToolEvent(card);
    if (existing && isTerminalToolEvent(existing)) {
        if (!incomingTerminal) return next;
        const sameCompleted =
            existing.status === "completed" && card.status === "completed" && existing.outcome === card.outcome && existing.code === card.code;
        const sameFailed =
            existing.status === "failed" && card.status === "failed" && existing.code === card.code && existing.errorClass === card.errorClass;
        const sameDeferred =
            existing.status === "deferred" && card.status === "deferred" && existing.deferredCode === card.deferredCode;
        if (sameCompleted) {
            const nextUndo = existing.undo ?? card.undo;
            const nextUndoStatus =
                existing.undoStatus === "undone" || card.undoStatus === "undone"
                    ? "undone"
                    : existing.undoStatus ?? card.undoStatus ?? (nextUndo ? "applied" : undefined);
            if (nextUndo !== existing.undo || nextUndoStatus !== existing.undoStatus) {
                next.toolEvents = upsertToolEvent(next.toolEvents, {
                    ...existing,
                    ...(nextUndo ? { undo: nextUndo } : {}),
                    ...(nextUndoStatus ? { undoStatus: nextUndoStatus } : {}),
                });
            }
            return next;
        }
        if (sameFailed || sameDeferred) return next;
        withToolConflict(next, existing, card, sequence, kind);
        return next;
    }
    next.toolEvents = upsertToolEvent(next.toolEvents, card);
    return next;
}

function pendingSummary(code: ToolPendingPayload["code"], summary?: string) {
    if (summary) return summary;
    if (code === "waiting_approval") return "等待确认画布操作";
    if (code === "waiting_input") return "等待表单回答";
    if (code === "waiting_media") return "等待后台媒体生成完成";
    if (code === "interrupted") return "租约中断，结果待核对";
    return "工具结果待核对";
}

export function pendingCard(payload: ToolPendingPayload, existing?: CanvasAgentToolEvent): CanvasAgentToolEvent {
    return {
        id: payload.callId,
        groupId: payload.groupId || existing?.groupId || payload.callId,
        name: payload.name,
        status: "pending",
        pendingCode: payload.code,
        summary: pendingSummary(payload.code, payload.summary),
        ...(payload.waitingCallId ? { waitingCallId: payload.waitingCallId } : {}),
        ...(payload.formId ? { formId: payload.formId } : {}),
        ...(payload.formVersion !== undefined ? { formVersion: payload.formVersion } : {}),
        ...(payload.approvalId ? { approvalId: payload.approvalId } : {}),
        ...(payload.taskId ? { taskId: payload.taskId } : {}),
        ...(payload.diagnosticId ? { diagnosticId: payload.diagnosticId } : {}),
        ...(existing?.arguments ? { arguments: existing.arguments } : {}),
        ...(payload.attempt !== undefined ? { attempt: payload.attempt } : {}),
        ...(payload.maxAttempts !== undefined ? { maxAttempts: payload.maxAttempts } : {}),
    };
}

function cardSummary(payload: { summary?: string; result?: Record<string, unknown> }): string | undefined {
    if (payload.summary) return payload.summary;
    const message = payload.result?.message;
    if (typeof message === "string" && message.trim()) return message;
    const summary = payload.result?.summary;
    if (typeof summary === "string" && summary.trim()) return summary;
    return undefined;
}

function resultString(result: Record<string, unknown>, key: string): string | undefined {
    const value = result[key];
    return typeof value === "string" && value.trim() ? value : undefined;
}

/** 将 canvas_changed 携带的撤销回执按 stepId 回填到对应工具卡，且保持 undoStatus 单调不退化。 */
export function attachUndoReceiptToToolEvents(
    events: CanvasAgentToolEvent[],
    receipt: CanvasUndoReceipt,
): CanvasAgentToolEvent[] {
    let changed = false;
    const next: CanvasAgentToolEvent[] = events.map((item) => {
        if (item.id !== receipt.stepId) return item;
        const nextUndoStatus: NonNullable<CanvasAgentToolEvent["undoStatus"]> =
            item.undoStatus === "undone" ? "undone" : item.undoStatus ?? "applied";
        changed = true;
        return { ...item, undo: receipt, undoStatus: nextUndoStatus };
    });
    return changed ? next : events;
}

export function completedCard(payload: ToolCompletedPayload, existing?: CanvasAgentToolEvent): CanvasAgentToolEvent {
    const nodeId = payload.nodeId || resultString(payload.result, "nodeId");
    const taskId = payload.taskId || resultString(payload.result, "taskId");
    const summary = cardSummary(payload);
    const receipt = projectCanvasAgentToolReceipt(payload.name, payload.result, payload.outcome, payload.delivery);
    const undo = extractCanvasUndoReceipt(payload) ?? existing?.undo;
    const undoStatus =
        existing?.undoStatus === "undone" || payload.undoStatus === "undone"
            ? "undone"
            : payload.undoStatus ?? existing?.undoStatus ?? (undo ? "applied" : undefined);
    return {
        id: payload.callId,
        groupId: payload.groupId || existing?.groupId || payload.callId,
        name: payload.name,
        status: "completed",
        outcome: payload.outcome,
        ...(summary ? { summary } : {}),
        ...(payload.code ? { code: payload.code } : {}),
        ...(nodeId ? { nodeId } : {}),
        ...(payload.nodeIds?.length ? { nodeIds: payload.nodeIds } : {}),
        ...(taskId ? { taskId } : {}),
        ...(payload.approvalId ? { approvalId: payload.approvalId } : {}),
        ...(payload.waitingCallId ? { waitingCallId: payload.waitingCallId } : {}),
        ...(payload.diagnosticId ? { diagnosticId: payload.diagnosticId } : {}),
        ...(payload.revision !== undefined ? { revision: payload.revision } : {}),
        ...(payload.mutationId ? { mutationId: payload.mutationId } : {}),
        ...(payload.delivery ? { delivery: payload.delivery } : {}),
        ...(receipt ? { receipt } : {}),
        ...(undo ? { undo } : {}),
        ...(undoStatus ? { undoStatus } : {}),
        ...(payload.attempt !== undefined ? { attempt: payload.attempt } : {}),
        ...(payload.maxAttempts !== undefined ? { maxAttempts: payload.maxAttempts } : {}),
        ...(payload.correctionStatus ? { correctionStatus: payload.correctionStatus } : {}),
        ...(existing?.arguments ? { arguments: existing.arguments } : {}),
    };
}

export function failedCard(payload: ToolFailedPayload, existing?: CanvasAgentToolEvent): CanvasAgentToolEvent {
    return {
        id: payload.callId,
        groupId: payload.groupId || existing?.groupId || payload.callId,
        name: payload.name,
        status: "failed",
        code: payload.code,
        errorClass: payload.errorClass,
        errorClassLabel: payload.errorClassLabel,
        retryable: payload.retryable,
        requiredAction: payload.requiredAction,
        summary: payload.message || "工具执行失败",
        ...(payload.reason ? { reason: payload.reason } : {}),
        ...(payload.taskSubmitted !== undefined ? { taskSubmitted: payload.taskSubmitted } : {}),
        ...(payload.correctionStatus ? { correctionStatus: payload.correctionStatus } : {}),
        ...(payload.field ? { field: payload.field } : {}),
        ...(payload.issue ? { issue: payload.issue } : {}),
        ...(payload.expected ? { expected: payload.expected } : {}),
        ...(payload.guidance ? { guidance: payload.guidance } : {}),
        ...(payload.exampleArguments ? { exampleArguments: payload.exampleArguments } : {}),
        ...(payload.diagnosticId ? { diagnosticId: payload.diagnosticId } : {}),
        ...(payload.attempt !== undefined ? { attempt: payload.attempt } : {}),
        ...(payload.maxAttempts !== undefined ? { maxAttempts: payload.maxAttempts } : {}),
    };
}

export function deferredCard(payload: ToolDeferredPayload, existing?: CanvasAgentToolEvent): CanvasAgentToolEvent {
    return {
        id: payload.callId,
        groupId: payload.groupId || existing?.groupId || payload.callId,
        name: payload.name,
        status: "deferred",
        deferredCode: payload.code,
        ...(payload.message || payload.reason ? { summary: payload.message || payload.reason } : {}),
        ...(payload.reason ? { reason: payload.reason } : {}),
        ...(payload.requiredAction ? { requiredAction: payload.requiredAction } : {}),
        ...(payload.waitingCallId ? { waitingCallId: payload.waitingCallId } : {}),
        ...(payload.approvalId ? { approvalId: payload.approvalId } : {}),
        ...(payload.userTaskId ? { userTaskId: payload.userTaskId } : {}),
        ...(payload.completedActions?.length ? { completedActions: payload.completedActions.map((item) => ({ ...item })) } : {}),
        ...(payload.attempt !== undefined ? { attempt: payload.attempt } : {}),
        ...(payload.maxAttempts !== undefined ? { maxAttempts: payload.maxAttempts } : {}),
    };
}

export function waitingCallState(payload: AgentWaitingCallPayload): CanvasAgentWaitingCall {
    return {
        waitingCallId: payload.waitingCallId,
        runtime: payload.runtime,
        ...(payload.kind ? { kind: payload.kind } : {}),
        callId: payload.callId,
        ...(payload.tool ? { tool: payload.tool } : {}),
        formId: payload.formId,
        formVersion: payload.formVersion,
        ...(payload.taskId ? { taskId: payload.taskId } : {}),
        ...(payload.batchId ? { batchId: payload.batchId } : {}),
        status: payload.status,
    };
}

/** 按序号单调更新上下文用量记录，忽略迟到旧序号。 */
export function applyContextUsagePayload(next: ServerRunMessageState, sequence: number, payload: ContextUsagePayload) {
    const state = next.contextUsage || {};
    if (payload.scope === "model_input") {
        const existing = state.modelInput;
        if (existing && existing.sequence >= sequence) return;
        next.contextUsage = {
            ...state,
            modelInput: { sequence, payload: cloneContextPayload(payload) } as StoredContextUsageRecord<ModelInputContextUsage>,
        };
        return;
    }
    const existing = state.session;
    if (existing && existing.sequence >= sequence) return;
    next.contextUsage = {
        ...state,
        session: { sequence, payload: cloneContextPayload(payload) } as StoredContextUsageRecord<SessionContextUsage>,
    };
}

/** 按等待调用阶段更新展示状态与提示文案（终态时跳过）。 */
export function applyWaitActivity(
    next: ServerRunMessageState,
    kind: "approval" | "form" | "media" | "media_batch",
    status: AgentWaitingCallPayload["status"],
) {
    if (next.terminal) return;
    const isMedia = kind === "media" || kind === "media_batch";
    if (status === "waiting") {
        next.status = "waiting";
        next.activity = kind === "approval"
            ? "等待确认画布操作，处理后将自动继续"
            : kind === "form"
                ? "等待表单回答，提交后自动继续"
                : kind === "media_batch"
                    ? "等待批量媒体生成完成，完成后自动继续"
                    : "等待后台媒体生成完成，完成后自动继续";
    } else if (status === "ready") {
        next.status = "waiting";
        next.activity = kind === "approval"
            ? "审批已处理，正在等待恢复原调用"
            : isMedia
                ? "媒体任务已完成，正在等待恢复原调用"
                : "答案已提交，正在等待恢复原调用";
    } else if (status === "resuming") {
        next.status = "thinking";
        next.activity = kind === "approval"
            ? "正在携带真实审批结果继续原调用"
            : isMedia
                ? "正在携带媒体生成结果继续原调用"
                : "正在携带表单结果继续原调用";
    } else if (status === "resumed") {
        next.status = "running";
        next.activity = "原调用已携带真实结果继续";
    } else if (status === "expired") {
        next.status = "waiting";
        next.activity = "等待已过期，原调用已停止";
    } else if (status === "cancelled") {
        next.status = "waiting";
        next.activity = "等待调用已取消";
    }
}

/** 应用权威终态快照字段（终态不可逆转，相同终态允许补齐文本与建议）。 */
export function applyTerminalSnapshot(
    next: ServerRunMessageState,
    snapshot: Pick<AgentRunSnapshot, "status" | "errorCode" | "error" | "finalText" | "suggestions">,
) {
    const { status, errorCode, error, finalText, suggestions } = snapshot;
    if (status === "failed") {
        if (!next.terminal || next.runStatus === "failed" || !next.runStatus) {
            clearAllEphemeral(next);
            next.runStatus = "failed";
            next.errorCode = errorCode || next.errorCode;
            next.error = canvasAgentUserErrorMessage({ code: next.errorCode, message: error || "" }, "Agent 执行失败");
            next.status = "error";
            next.terminal = true;
            next.activity = undefined;
        }
    } else if (status === "cancelled") {
        if (!next.terminal || next.runStatus === "cancelled" || !next.runStatus) {
            clearAllEphemeral(next);
            next.runStatus = "cancelled";
            next.status = "success";
            next.terminal = true;
            next.activity = undefined;
        }
    } else if (status === "completed") {
        if (!next.terminal || next.runStatus === "completed" || !next.runStatus) {
            clearAllEphemeral(next);
            // 快照和事件都携带完整正文，只替换，不在流式正文末尾追加。
            if (finalText) {
                next.committedSegments = [{ id: "__final__", text: finalText }];
                syncCommittedText(next);
            }
            next.suggestions = suggestions;
            next.runStatus = "completed";
            next.status = "success";
            next.terminal = true;
            next.activity = undefined;
        }
    }
}
