import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import { canvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import type { CanvasAgentMemoryUpdate, CanvasAgentToolEvent } from "@/shared/types/canvas";
import type {
    AgentRunEvent,
    ToolCompletedPayload,
    ToolDeferredPayload,
    ToolFailedPayload,
    ToolPendingPayload,
    ToolStartedPayload,
} from "@/features/canvas/services/api/agent-run";

import { extractCanvasUndoReceipt, markToolEventsUndone } from "../agent-canvas-undo";
import { appendActivity, discardReasoning, upsertToolEvent } from "../canvas-activity";
import { mergeAgentMediaBatchProgress } from "./media-batch-progress";
import {
    appendCommittedDelta,
    applyContextUsagePayload,
    applyProtocolIssue,
    applyTerminalSnapshot,
    applyWaitActivity,
    attachUndoReceiptToToolEvents,
    clearAllEphemeral,
    clearEphemeralForMessage,
    clearEphemeralReasoningForMessage,
    clearEphemeralTextForMessage,
    cloneState,
    completedCard,
    deferredCard,
    ephemeralReasoningSegmentId,
    failedCard,
    findToolEvent,
    isAgentRunTerminalStatus,
    isTerminalToolEvent,
    mergeToolCard,
    pendingCard,
    pushProtocolIssue,
    trimCommittedTrailingRunes,
    upsertCommittedSegment,
    waitingCallState,
    type ServerRunMessageState,
} from "./state";

type ToolRunEvent = Extract<
    AgentRunEvent,
    { kind: "tool_started" | "tool_pending" | "tool_completed" | "tool_failed" | "tool_deferred" }
>;

function reduceToolEvent(next: ServerRunMessageState, event: ToolRunEvent): ServerRunMessageState {
    // 先按连续序号定位，再合并事实；即使投影已有终态也不能跳过首次位置。
    next.activityTimeline = appendActivity(next.activityTimeline, event.payload);
    // 事实水位不能截断连续流：先定位，再跳过已由快照覆盖的旧阶段。
    if (event.sequence <= (next.toolFactWatermarks?.get(event.payload.callId) ?? 0)) {
        if (event.kind === "tool_started") {
            const existing = findToolEvent(next.toolEvents, event.payload.callId);
            if (existing && existing.name === event.payload.name) {
                next.toolEvents = upsertToolEvent(next.toolEvents, {
                    ...existing,
                    groupId: existing.groupId === existing.id ? event.payload.groupId || existing.id : existing.groupId,
                    ...(event.payload.arguments && !existing.arguments ? { arguments: event.payload.arguments } : {}),
                });
            }
        }
        return next;
    }

    switch (event.kind) {
        case "tool_started": {
            const payload: ToolStartedPayload = event.payload;
            const existing = findToolEvent(next.toolEvents, payload.callId);
            if (existing && (isTerminalToolEvent(existing) || existing.status === "pending")) {
                // 回放开始事件可补齐快照省略的参数与分组，不能回退执行状态。
                next.toolEvents = upsertToolEvent(next.toolEvents, {
                    ...existing,
                    groupId: payload.groupId || existing.groupId,
                    ...(payload.arguments ? { arguments: payload.arguments } : {}),
                });
                return next;
            }
            const presentation = canvasAgentToolPresentation(payload.name);
            const summary = payload.summary || presentation.runningLabel;
            const card: CanvasAgentToolEvent = {
                id: payload.callId,
                groupId: payload.groupId || existing?.groupId || payload.callId,
                name: payload.name,
                status: "running",
                summary,
                ...(payload.arguments ? { arguments: payload.arguments } : {}),
                ...(payload.attempt !== undefined ? { attempt: payload.attempt } : {}),
                ...(payload.maxAttempts !== undefined ? { maxAttempts: payload.maxAttempts } : {}),
            };
            next.toolEvents = upsertToolEvent(next.toolEvents, card);
            if (!next.terminal) {
                next.status = "running";
                next.activity = summary;
            }
            return next;
        }
        case "tool_pending": {
            const payload: ToolPendingPayload = event.payload;
            const existing = findToolEvent(next.toolEvents, payload.callId);
            if (isTerminalToolEvent(existing)) return next;
            const card = pendingCard(payload, existing);
            next.toolEvents = upsertToolEvent(next.toolEvents, card);
            if (!next.terminal) {
                if (payload.code === "waiting_approval" || payload.code === "waiting_input") {
                    next.waitingKind = payload.code === "waiting_approval" ? "approval" : "form";
                    next.status = "waiting";
                    next.activity = payload.code === "waiting_approval" ? "等待确认画布操作，处理后将自动继续" : "等待表单回答，提交后自动继续";
                } else if (payload.code === "waiting_media") {
                    next.waitingKind = payload.kind === "media_batch" ? "media_batch" : "media";
                    next.status = "waiting";
                    next.activity = payload.summary || "等待后台媒体生成完成，完成后自动继续";
                } else {
                    next.status = "waiting";
                    next.activity = card.summary || "工具结果待核对";
                }
            }
            return next;
        }
        case "tool_completed": {
            const raw = event.payload as unknown as Record<string, unknown>;
            const result = event.payload.result as unknown;
            const outcome = event.payload.outcome;
            const invalid =
                outcome === undefined ||
                !result ||
                typeof result !== "object" ||
                Array.isArray(result) ||
                (result as Record<string, unknown>).ok === false ||
                (result as Record<string, unknown>).code === "waiting_approval" ||
                (result as Record<string, unknown>).code === "waiting_input";
            if (invalid) {
                return applyProtocolIssue(next, {
                    code: "invalid_event",
                    message: "tool_completed 事件缺少终态 outcome 或携带等待/失败结果，待核对",
                    sequence: event.sequence,
                    kind: event.kind,
                    ...(typeof raw.callId === "string" ? { toolCallId: raw.callId } : {}),
                    ...(typeof raw.name === "string" ? { toolName: raw.name } : {}),
                });
            }
            const payload: ToolCompletedPayload = event.payload;
            const existing = findToolEvent(next.toolEvents, payload.callId);
            const card = completedCard(payload, existing);
            const merged = mergeToolCard(next, card, event.sequence, event.kind);
            if (payload.diagnosticId) merged.diagnosticId = payload.diagnosticId;
            if (!merged.terminal) {
                merged.status = "running";
                merged.activity = undefined;
            }
            return merged;
        }
        case "tool_failed": {
            const payload: ToolFailedPayload = event.payload;
            const existing = findToolEvent(next.toolEvents, payload.callId);
            const card = failedCard(payload, existing);
            const merged = mergeToolCard(next, card, event.sequence, event.kind);
            if (payload.diagnosticId) merged.diagnosticId = payload.diagnosticId;
            if (!merged.terminal) {
                merged.status = "running";
                merged.activity = undefined;
            }
            return merged;
        }
        case "tool_deferred": {
            const payload: ToolDeferredPayload = event.payload;
            const existing = findToolEvent(next.toolEvents, payload.callId);
            const card = deferredCard(payload, existing);
            const merged = mergeToolCard(next, card, event.sequence, event.kind);
            if (!merged.terminal) {
                merged.status = "running";
                merged.activity = undefined;
            }
            return merged;
        }
    }
}

function reduceEvent(state: ServerRunMessageState, event: AgentRunEvent): ServerRunMessageState {
    const next = cloneState(state);
    next.lastEventSeq = event.sequence;
    next.pendingEvents = next.pendingEvents.filter((item) => item.sequence > event.sequence);

    if (
        event.kind === "tool_started" ||
        event.kind === "tool_pending" ||
        event.kind === "tool_completed" ||
        event.kind === "tool_failed" ||
        event.kind === "tool_deferred"
    ) {
        return reduceToolEvent(next, event);
    }

    switch (event.kind) {
        case "run_status": {
            const payload = event.payload;
            if (next.terminal && !isAgentRunTerminalStatus(payload.status)) return next;
            if (isAgentRunTerminalStatus(payload.status)) {
                if (next.terminal && next.runStatus && next.runStatus !== payload.status) {
                    pushProtocolIssue(next, {
                        code: "terminal_conflict",
                        message: `Run 已处于终态 ${next.runStatus}，忽略迟到状态 ${payload.status}`,
                        sequence: event.sequence,
                        kind: event.kind,
                    });
                    return next;
                }
                clearAllEphemeral(next);
                next.runStatus = payload.status;
                next.terminal = true;
                if (payload.status === "failed") {
                    next.status = "error";
                    next.errorCode = payload.errorCode || next.errorCode;
                    next.error = canvasAgentUserErrorMessage({ code: next.errorCode, message: payload.error || "" }, "Agent 执行失败");
                } else if (payload.status === "cancelled") {
                    next.status = "success";
                    next.errorCode = payload.errorCode || next.errorCode;
                } else {
                    next.status = "success";
                }
                next.activity = undefined;
                return next;
            }
            next.runStatus = payload.status;
            if (payload.status === "waiting_input" || payload.status === "waiting_approval") {
                next.waitingKind = payload.status === "waiting_approval" ? "approval" : "form";
                next.status = "waiting";
                next.activity = payload.status === "waiting_approval" ? "等待确认画布操作，处理后将自动继续" : "等待表单回答，提交后自动继续";
            } else if (payload.status === "waiting_media") {
                next.waitingKind = next.waitingKind === "media_batch" ? "media_batch" : "media";
                next.status = "waiting";
                next.activity = "等待后台媒体生成完成，完成后自动继续";
            } else if (payload.status === "queued" || payload.status === "running") {
                next.status = "thinking";
                next.activity = undefined;
            }
            return next;
        }
        case "waiting_call": {
            const payload = event.payload;
            // Run 已终态时迟到等待不写入任何状态，更不能覆盖终态；投影已覆盖的更旧等待事件不回退。
            if (next.terminal) return next;
            if (event.sequence <= (next.waitingCallSequence ?? 0)) return next;
            next.waitingCall = waitingCallState(payload);
            next.waitingCallSequence = event.sequence;
            const kind: "approval" | "form" | "media" | "media_batch" =
                payload.kind === "approval" || payload.kind === "form" || payload.kind === "media" || payload.kind === "media_batch"
                    ? payload.kind
                    : next.waitingKind || (payload.tool === "present_choices" ? "form" : "approval");
            next.waitingKind = kind;
            const tool = findToolEvent(next.toolEvents, payload.callId);
            if (isTerminalToolEvent(tool)) return next;
            applyWaitActivity(next, kind, payload.status);
            return next;
        }
        case "media_batch_progress": {
            next.mediaBatch = mergeAgentMediaBatchProgress(next.mediaBatch, event.payload);
            return next;
        }
        case "compaction": {
            if (event.payload.compactionFailed === true) {
                next.activity = event.payload.factsPreserved === true ? "上下文压缩失败，已保留确定事实" : "上下文压缩失败";
            }
            return next;
        }
        case "message_start": {
            // 严禁在此清理临时缓冲：允许先到的 agent_delta 保留完整开头，仅在 model_retry 或 message_end 清理。
            if (!next.streamProgress[event.payload.messageId]) {
                next.streamProgress[event.payload.messageId] = {};
            }
            if (!next.terminal) {
                next.status = "running";
                next.activity = "正在生成";
            }
            return next;
        }
        case "message_delta":
        case "reasoning_delta": {
            const { messageId, delta } = event.payload;
            const thinking = event.kind === "reasoning_delta";
            if (delta) {
                if (thinking) {
                    clearEphemeralReasoningForMessage(next, messageId);
                    next.activityTimeline = appendActivity(next.activityTimeline, delta, event.sequence);
                } else {
                    clearEphemeralTextForMessage(next, messageId);
                    appendCommittedDelta(next, messageId, delta);
                }
                next.streamProgress[messageId] = { ...next.streamProgress[messageId], [thinking ? "reasoning" : "text"]: true };
            }
            if (!next.terminal) {
                next.status = thinking ? "thinking" : "running";
                next.activity = thinking ? "正在思考" : undefined;
            }
            return next;
        }
        case "message_end": {
            const { messageId, text, reasoning } = event.payload;
            const streamed = next.streamProgress[messageId];
            // 持久化检查点到达：先清空同 ID 临时文本缓冲，再按 messageId 幂等原地更新或追加 committedSegments（绝不双拼）。
            clearEphemeralTextForMessage(next, messageId);
            if (text !== undefined && text.length > 0) {
                const hasExistingSegment = next.committedSegments.some((segment) => segment.id === messageId);
                if (hasExistingSegment || !streamed?.text) {
                    upsertCommittedSegment(next, messageId, text);
                }
            }

            // 思考流同理：原地将临时 reasoning 占位段原子替换为权威 reasoning，保留时间线位置。
            delete next.ephemeralReasoning[messageId];
            const ephemeralSegId = ephemeralReasoningSegmentId(messageId);
            const ephemeralIndex = next.activityTimeline.findIndex(
                (segment) => segment.kind === "reasoning" && segment.id === ephemeralSegId,
            );
            if (reasoning && !streamed?.reasoning) {
                if (ephemeralIndex >= 0) {
                    next.activityTimeline[ephemeralIndex] = {
                        kind: "reasoning",
                        id: `reasoning-${event.sequence}`,
                        text: reasoning,
                    };
                } else {
                    next.activityTimeline = appendActivity(next.activityTimeline, reasoning, event.sequence);
                }
            } else if (ephemeralIndex >= 0) {
                next.activityTimeline.splice(ephemeralIndex, 1);
            }

            next.streamProgress[messageId] = { text: true, reasoning: true };
            if (!next.terminal) {
                next.status = "running";
                next.activity = undefined;
            }
            return next;
        }
        case "memory_updated": {
            const payload = event.payload;
            const update: CanvasAgentMemoryUpdate = {
                revisionId: payload.revisionId,
                status: payload.status,
                ...(payload.summary ? { summary: payload.summary } : {}),
                ...(payload.changes?.length ? { changes: payload.changes } : {}),
                ...(payload.charCount !== undefined ? { charCount: payload.charCount } : {}),
                ...(payload.capacity !== undefined ? { capacity: payload.capacity } : {}),
                ...(payload.revision !== undefined ? { revision: payload.revision } : {}),
            };
            const existingIndex = next.memoryUpdates.findIndex((item) => item.revisionId === payload.revisionId);
            next.memoryUpdates =
                existingIndex < 0
                    ? [...next.memoryUpdates, update]
                    : next.memoryUpdates.map((item, index) => (index === existingIndex ? { ...item, ...update } : item));
            return next;
        }
        case "context_usage": {
            applyContextUsagePayload(next, event.sequence, event.payload);
            return next;
        }
        case "thinking_adjusted": {
            if (!next.terminal && event.payload.from && event.payload.to) {
                next.activity = `思考深度临时降级：${event.payload.from} → ${event.payload.to}`;
            }
            return next;
        }
        case "model_retry": {
            // 优先直接清空对应 messageId 的临时流式缓冲；未指定 messageId 时清空全部未提交临时缓冲。
            if (event.payload.messageId) {
                clearEphemeralForMessage(next, event.payload.messageId);
            } else {
                clearAllEphemeral(next);
            }
            const discardText = event.payload.discardTextRunes || 0;
            const discardCount = event.payload.discardReasoningRunes || 0;
            if (discardText > 0) {
                trimCommittedTrailingRunes(next, discardText);
            }
            if (discardCount > 0) {
                next.activityTimeline = discardReasoning(next.activityTimeline, discardCount);
            }
            if (!next.terminal) {
                next.status = "thinking";
                next.activity = "模型请求失败，正在重试";
            }
            return next;
        }
        case "route_changed": {
            if (!next.terminal) {
                next.activity = "已切换备用模型线路";
                next.status = "thinking";
            }
            return next;
        }
        case "canvas_changed": {
            const undo = extractCanvasUndoReceipt(event.payload);
            if (undo) {
                next.toolEvents = attachUndoReceiptToToolEvents(next.toolEvents, undo);
            }
            return next;
        }
        case "canvas_undone": {
            next.toolEvents = markToolEventsUndone(next.toolEvents, event.payload.stepId, event.runId);
            return next;
        }
        case "task_facts":
            return next;
        case "run_completed": {
            if (next.terminal && next.runStatus && isAgentRunTerminalStatus(next.runStatus) && next.runStatus !== "completed") {
                pushProtocolIssue(next, {
                    code: "terminal_conflict",
                    message: `Run 已处于终态 ${next.runStatus}，忽略迟到完成事件`,
                    sequence: event.sequence,
                    kind: event.kind,
                });
                return next;
            }
            applyTerminalSnapshot(next, { status: "completed", finalText: event.payload.text, suggestions: event.payload.suggestions });
            return next;
        }
        case "run_failed": {
            if (next.terminal && next.runStatus && isAgentRunTerminalStatus(next.runStatus) && next.runStatus !== "failed") {
                pushProtocolIssue(next, {
                    code: "terminal_conflict",
                    message: `Run 已处于终态 ${next.runStatus}，忽略迟到失败事件`,
                    sequence: event.sequence,
                    kind: event.kind,
                });
                return next;
            }
            clearAllEphemeral(next);
            next.runStatus = "failed";
            next.errorCode = event.payload.code || next.errorCode;
            next.error = canvasAgentUserErrorMessage({ code: next.errorCode, message: event.payload.error || "" }, "Agent 执行失败");
            next.status = "error";
            next.activity = undefined;
            next.terminal = true;
            return next;
        }
        case "run_cancelled": {
            if (next.terminal && next.runStatus && isAgentRunTerminalStatus(next.runStatus) && next.runStatus !== "cancelled") {
                pushProtocolIssue(next, {
                    code: "terminal_conflict",
                    message: `Run 已处于终态 ${next.runStatus}，忽略迟到取消事件`,
                    sequence: event.sequence,
                    kind: event.kind,
                });
                return next;
            }
            clearAllEphemeral(next);
            next.runStatus = "cancelled";
            next.status = "success";
            next.activity = undefined;
            next.terminal = true;
            return next;
        }
    }
}

/** 连续归约单条事件，并保护已核实的等待阶段不被补流中的旧增量覆盖。 */
export function applyContiguousEvent(state: ServerRunMessageState, event: AgentRunEvent): ServerRunMessageState {
    const next = reduceEvent(state, event);
    // 补流仍消费全部正文和活动，但不能让旧增量将已核实的等待阶段切回思考/运行中。
    if (!next.terminal && state.waitingCall?.status === "waiting" && event.sequence <= (state.waitingCallSequence ?? 0)) {
        next.runStatus = state.runStatus;
        next.waitingKind = state.waitingKind;
        next.status = state.status;
        next.activity = state.activity;
    }
    return next;
}
