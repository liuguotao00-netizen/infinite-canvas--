import type { CanvasAssistantMessage } from "@/shared/types/canvas";
import { CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION, type CanvasAgentProtocolIssue } from "@/shared/types/canvas-agent";
import type { AgentEphemeralDelta, AgentRunEvent, AgentRunSnapshot } from "@/features/canvas/services/api/agent-run";

import { appendActivity, upsertToolEvent } from "../canvas-activity";
import { mergeAgentMediaBatchProgress } from "./media-batch-progress";
import { applyContiguousEvent } from "./reducers";
import {
    applyContextUsagePayload,
    applyProtocolIssue,
    applyTerminalSnapshot,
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
    syncDisplayText,
    waitingCallState,
    type ServerRunMessageState,
} from "./state";

function recomputeGap(state: ServerRunMessageState): ServerRunMessageState {
    const first = state.pendingEvents[0];
    return {
        ...state,
        sequenceGap: first ? { expected: state.lastEventSeq + 1, received: first.sequence } : undefined,
    };
}

function drainPendingEvents(next: ServerRunMessageState) {
    let pending = next.pendingEvents.find((item) => item.sequence === next.lastEventSeq + 1);
    while (pending) {
        const updated = applyContiguousEvent(next, pending);
        Object.assign(next, updated);
        if (next.terminal) next.pendingTerminal = undefined;
        next.pendingEvents = next.pendingEvents.filter((item) => item.sequence > next.lastEventSeq);
        pending = next.pendingEvents.find((item) => item.sequence === next.lastEventSeq + 1);
    }
}

function promotePendingTerminal(next: ServerRunMessageState) {
    const pending = next.pendingTerminal;
    if (!pending || next.terminal) return;
    if (next.lastEventSeq < pending.latestEventSeq) return;
    next.pendingTerminal = undefined;
    applyTerminalSnapshot(next, pending);
}

/**
 * 归约非持久化临时流式增量（SSE event: agent_delta）：
 * - 按 messageId 隔离写入 ephemeralText/ephemeralReasoning 并实时合并展示给 UI；
 * - 绝不推进 lastEventSeq，绝不覆盖已由持久化检查点（message_end）确认的消息；
 * - 后续到达的权威 message_end 将原子替换对应 messageId 临时缓冲。
 */
export function applyServerRunEphemeralDelta(state: ServerRunMessageState, delta: AgentEphemeralDelta): ServerRunMessageState {
    if (state.terminal || !delta.delta) return state;
    if (state.runId && delta.runId !== state.runId) return state;
    const progress = state.streamProgress[delta.messageId];
    if (delta.kind === "text") {
        if (progress?.text) return state;
        // 高频临时文本增量只浅拷贝实际变更的字段，避免每条 delta 深克隆工具卡/上下文用量/已提交段数组。
        const hasId = delta.messageId in state.ephemeralText;
        const ephemeralTextOrder = hasId ? state.ephemeralTextOrder : [...state.ephemeralTextOrder, delta.messageId];
        const ephemeralText = {
            ...state.ephemeralText,
            [delta.messageId]: (state.ephemeralText[delta.messageId] || "") + delta.delta,
        };
        const next: ServerRunMessageState = {
            ...state,
            ephemeralText,
            ephemeralTextOrder,
        };
        syncDisplayText(next);
        if (!next.terminal) {
            next.status = "running";
            next.activity = undefined;
        }
        return next;
    }
    if (progress?.reasoning) return state;
    const combined = (state.ephemeralReasoning[delta.messageId] || "") + delta.delta;
    const ephemeralReasoning = {
        ...state.ephemeralReasoning,
        [delta.messageId]: combined,
    };
    const segId = ephemeralReasoningSegmentId(delta.messageId);
    const existingIndex = state.activityTimeline.findIndex((segment) => segment.kind === "reasoning" && segment.id === segId);
    const activityTimeline = state.activityTimeline.slice();
    if (existingIndex >= 0) {
        activityTimeline[existingIndex] = { kind: "reasoning", id: segId, text: combined };
    } else {
        activityTimeline.push({ kind: "reasoning", id: segId, text: combined });
    }
    const next: ServerRunMessageState = {
        ...state,
        ephemeralReasoning,
        activityTimeline,
    };
    if (!next.terminal) {
        next.status = "thinking";
        next.activity = "正在思考";
    }
    return next;
}

/** 订阅层上报损坏/未知/旧协议事件时使用：只有确认紧邻连续游标且身份可信的坏事件才同步游标与传输位置。 */
export function applyServerRunProtocolIssue(
    state: ServerRunMessageState,
    issue: CanvasAgentProtocolIssue,
    trustedNext = false,
): ServerRunMessageState {
    const next = applyProtocolIssue(cloneState(state), issue);
    if (!trustedNext || issue.sequence === undefined || !Number.isSafeInteger(issue.sequence)) return next;
    if (issue.sequence !== state.lastEventSeq + 1) return next;
    if (issue.toolCallId) next.activityTimeline = appendActivity(next.activityTimeline, { callId: issue.toolCallId });
    next.lastEventSeq = issue.sequence;
    drainPendingEvents(next);
    promotePendingTerminal(next);
    return recomputeGap(next);
}

/** 服务端取消/终态响应已是权威终态：立即收尾而不等待事件水位，避免残留运行态或假成功。 */
export function applyServerRunTerminalSnapshot(
    state: ServerRunMessageState,
    snapshot: AgentRunSnapshot,
): ServerRunMessageState {
    if (!snapshot.status || !isAgentRunTerminalStatus(snapshot.status)) return state;
    const next = cloneState(state);
    if (snapshot.id) next.runId = snapshot.id;
    next.pendingTerminal = undefined;
    applyTerminalSnapshot(next, snapshot);
    return next;
}

/** 归约 API Run 事件：重复/迟到按 sequence 去重，缺口缓冲不推进游标，补齐后按序应用。 */
export function applyServerRunEvent(state: ServerRunMessageState, event: AgentRunEvent): ServerRunMessageState {
    if (!Number.isSafeInteger(event.sequence) || event.sequence < 1) {
        return applyProtocolIssue(cloneState(state), { code: "invalid_event", message: "事件 sequence 无效，待核对", kind: event.kind });
    }
    if (event.sequence <= state.lastEventSeq) return state;
    if (event.sequence > state.lastEventSeq + 1) {
        if (state.pendingEvents.some((item) => item.sequence === event.sequence)) return state;
        const pendingEvents = [...state.pendingEvents, event].sort((left, right) => left.sequence - right.sequence);
        return recomputeGap({ ...cloneState(state), pendingEvents });
    }
    let next = applyContiguousEvent(state, event);
    if (next.terminal) next.pendingTerminal = undefined;
    drainPendingEvents(next);
    promotePendingTerminal(next);
    next = recomputeGap({ ...next, pendingEvents: next.pendingEvents.filter((item) => item.sequence > next.lastEventSeq) });
    return next;
}

/** 合并权威 Run 快照及其版本化投影，保持水位单调与工具卡终态不倒退。 */
export function applyServerRunSnapshot(state: ServerRunMessageState, snapshot: AgentRunSnapshot): ServerRunMessageState {
    // 旧快照即使领先于本地连续游标，也不能覆盖已观察到的更新阶段或水位。
    if (snapshot.latestEventSeq < Math.max(state.lastEventSeq, state.snapshotWatermark ?? 0)) return state;
    const next = cloneState(state);
    if (snapshot.id) next.runId = snapshot.id;
    if (snapshot.thinkingLevel) next.thinkingLevel = snapshot.thinkingLevel;
    next.snapshotWatermark = snapshot.latestEventSeq;

    const projection = snapshot.projection;
    if (projection) {
        const validVersion = projection.version === CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION;
        const validWatermark = projection.eventWatermark === snapshot.latestEventSeq;
        if (!validVersion || !validWatermark || !Array.isArray(projection.tools) || !Array.isArray(projection.contextUsage)) {
            pushProtocolIssue(next, {
                code: "projection_version_mismatch",
                message: "快照投影版本或事件水位与当前终态契约不一致，未采用投影，需回读事件核对",
                kind: "run_snapshot",
                sequence: snapshot.latestEventSeq,
            });
        } else if (projection.eventWatermark >= next.lastEventSeq) {
            const watermark = projection.eventWatermark;
            // 水位仅约束该投影明确覆盖的调用；不抬高连续游标，不占时间线位置。
            const covered = new Map(next.toolFactWatermarks);
            next.toolFactWatermarks = covered;
            for (const entry of projection.tools) {
                const callId = entry.payload.callId;
                if ((covered.get(callId) ?? -1) > watermark) continue;
                covered.set(callId, watermark);
                const existing = findToolEvent(next.toolEvents, callId);
                if (entry.kind === "tool_pending") {
                    if (isTerminalToolEvent(existing)) continue;
                    const card = pendingCard(entry.payload, existing);
                    next.toolEvents = upsertToolEvent(next.toolEvents, card);
                } else if (entry.kind === "tool_completed") {
                    const merged = mergeToolCard(next, completedCard(entry.payload, existing), watermark, entry.kind);
                    Object.assign(next, merged);
                } else if (entry.kind === "tool_failed") {
                    const merged = mergeToolCard(next, failedCard(entry.payload, existing), watermark, entry.kind);
                    Object.assign(next, merged);
                } else {
                    const merged = mergeToolCard(next, deferredCard(entry.payload, existing), watermark, entry.kind);
                    Object.assign(next, merged);
                }
            }
            if (watermark >= (next.waitingCallSequence ?? 0)) {
                next.waitingCall = projection.waitingCall ? waitingCallState(projection.waitingCall) : undefined;
                next.waitingCallSequence = watermark;
            }
            if (projection.mediaBatch) {
                next.mediaBatch = mergeAgentMediaBatchProgress(next.mediaBatch, projection.mediaBatch);
            }
            for (const entry of projection.contextUsage) {
                const existing = entry.payload.scope === "model_input" ? next.contextUsage?.modelInput : next.contextUsage?.session;
                if (existing && existing.sequence >= entry.sequence) continue;
                applyContextUsagePayload(next, entry.sequence, entry.payload);
            }
        }
    }

    if (snapshot.status) {
        if (snapshot.status === "failed" || snapshot.status === "cancelled" || snapshot.status === "completed") {
            if (next.lastEventSeq >= snapshot.latestEventSeq) {
                next.pendingTerminal = undefined;
                applyTerminalSnapshot(next, snapshot);
            } else {
                // 已观察到终态但尚未消费至终态水位：保留 runId 与订阅，继续归约剩余正文后再收尾一次。
                next.pendingTerminal = {
                    status: snapshot.status,
                    finalText: snapshot.finalText,
                    suggestions: snapshot.suggestions,
                    ...(snapshot.errorCode ? { errorCode: snapshot.errorCode } : {}),
                    ...(snapshot.error ? { error: snapshot.error } : {}),
                    latestEventSeq: snapshot.latestEventSeq,
                };
            }
        } else if (!next.terminal && !next.pendingTerminal) {
            next.runStatus = snapshot.status;
            if (snapshot.status === "waiting_input" || snapshot.status === "waiting_approval") {
                next.waitingKind = snapshot.status === "waiting_approval" ? "approval" : "form";
                next.status = "waiting";
                next.activity = snapshot.status === "waiting_approval" ? "等待确认画布操作，处理后将自动继续" : "等待表单回答，提交后自动继续";
            } else if (snapshot.status === "waiting_media") {
                next.waitingKind = next.waitingKind === "media_batch" ? "media_batch" : "media";
                next.status = "waiting";
                next.activity = "等待后台媒体生成完成，完成后自动继续";
            } else {
                next.status = "thinking";
                next.activity = undefined;
            }
        }
    }
    promotePendingTerminal(next);
    return recomputeGap(next);
}

/** 将归约后的 Run 消息状态投影为前端消息补丁。 */
export function serverRunStateToMessagePatch(state: ServerRunMessageState): Partial<CanvasAssistantMessage> {
    const errorMessage = state.status === "error" ? (state.error || "Agent 执行失败") : undefined;
    return {
        text: state.text || (errorMessage ?? ""),
        committedText: state.committedText,
        committedSegments: state.committedSegments,
        ...(state.mediaBatch ? { mediaBatch: state.mediaBatch } : {}),
        suggestions: state.terminal && state.runStatus === "completed" ? state.suggestions : undefined,
        streamProgress: state.streamProgress,
        status: state.status,
        error: errorMessage,
        activity: state.activity,
        ...(state.diagnosticId ? { diagnosticId: state.diagnosticId } : {}),
        waitingCall: state.waitingCall,
        toolEvents: state.toolEvents,
        activityTimeline: state.activityTimeline,
        memoryUpdates: state.memoryUpdates,
        ...(state.protocolIssues.length ? { protocolIssues: state.protocolIssues } : {}),
    };
}
