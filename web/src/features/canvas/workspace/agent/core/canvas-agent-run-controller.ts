import type { ApiCanvasAgentContextUsageState, ApiCanvasAssistantSession, CanvasAssistantMessage } from "@/shared/types/canvas";
import {
    cancelCanvasAgentRun,
    createCanvasAgentRun,
    getCanvasAgentRun,
    subscribeCanvasAgentRunEvents,
    type AgentCanvasChangedPayload,
    type AgentCanvasUndonePayload,
    type AgentRunSnapshot,
    type CreateCanvasAgentRunInput,
} from "@/features/canvas/services/api/agent-run";
import { isAbortError } from "@/shared/lib/abort-error";
import { canvasAgentUserErrorMessage } from "@/features/canvas/lib/canvas-agent-error";
import {
    applyServerRunEphemeralDelta,
    applyServerRunEvent,
    applyServerRunProtocolIssue,
    applyServerRunSnapshot,
    applyServerRunTerminalSnapshot,
    createServerRunMessageState,
    serverRunStateToMessagePatch,
    type ServerRunMessageState,
} from "./server-events";

type StartCanvasAgentRunInput = {
    sessionId: string;
    messageId: string;
    request: CreateCanvasAgentRunInput;
};

type AgentRunSessionPatch = Omit<Partial<ApiCanvasAssistantSession>, "contextUsage"> & {
    contextUsage?: ApiCanvasAgentContextUsageState | null;
};

export type CanvasAgentRunUpdate = {
    sessionId: string;
    messageId: string;
    runId: string;
    patch: Partial<CanvasAssistantMessage>;
    sessionPatch: AgentRunSessionPatch;
    terminal: boolean;
    /** 仅来自高频非持久化 `agent_delta` 的打字机/思考流更新；消费方应写入局部瞬态 overlay，不触发画布持久 store 重写。 */
    ephemeral?: boolean;
};

/** 流式临时增量最小合帧间隔（约 30fps），把高频 token 突发合并为平稳帧更新，避免主线程卡顿。 */
const EPHEMERAL_DELTA_FLUSH_INTERVAL_MS = 32;

type RunBinding = {
    runId: string;
    sessionId: string;
    messageId: string;
    state: ServerRunMessageState;
    abort: AbortController;
    subscription: Promise<void>;
    finished: boolean;
    deltaFlushTimer: ReturnType<typeof setTimeout> | null;
    lastDeltaNotifyAt: number;
};

type ControllerOptions = {
    onUpdate: (update: CanvasAgentRunUpdate) => void;
    /** 等待/审批等交互语义变化时携带原绑定会话与 Run 身份通知回读权威 work/actions 查询。 */
    onInteractionChanged?: (binding: { conversationId: string; runId: string; messageId: string }) => void;
    /** 服务端工具已修改画布并提交后触发；统一入口按版本应用增量，缺口或不可信时受控回读。 */
    onCanvasChanged?: (payload: AgentCanvasChangedPayload) => void;
    /** 服务端单步 CAS 撤销成功并下发 canvas_undone 时触发远端画布同步刷新。 */
    onCanvasUndone?: (payload: AgentCanvasUndonePayload) => void;
};

const INTERACTION_EVENT_KINDS = new Set([
    "waiting_call", "tool_pending", "tool_completed", "tool_failed", "tool_deferred", "run_status", "run_completed", "run_failed", "run_cancelled",
]);

function combineSignals(base: AbortSignal, external?: AbortSignal): { signal: AbortSignal; cleanup: () => void } {
    if (!external) return { signal: base, cleanup: () => undefined };
    if (typeof AbortSignal.any === "function") {
        return { signal: AbortSignal.any([base, external]), cleanup: () => undefined };
    }
    const controller = new AbortController();
    const onAbort = (source: AbortSignal) => {
        if (!controller.signal.aborted) {
            controller.abort(source.reason ?? new DOMException("请求已中止", "AbortError"));
        }
    };
    const onBase = () => onAbort(base);
    const onExternal = () => onAbort(external);
    if (base.aborted) onBase();
    else if (external.aborted) onExternal();
    else {
        base.addEventListener("abort", onBase, { once: true });
        external.addEventListener("abort", onExternal, { once: true });
    }
    return {
        signal: controller.signal,
        cleanup: () => {
            base.removeEventListener("abort", onBase);
            external.removeEventListener("abort", onExternal);
        },
    };
}

/** Run 生命周期控制器：create / subscribe / 指数退避重连 / cancel / 刷新恢复，不渲染 UI。 */
export class CanvasAgentRunController {
    private readonly active = new Map<string, RunBinding>();
    private readonly options: ControllerOptions;
    private readonly lifecycleAbort = new AbortController();
    private disposed = false;

    constructor(options: ControllerOptions) {
        this.options = options;
    }

    isActive(sessionId: string) {
        return !this.disposed && this.active.has(sessionId);
    }

    async startRun(input: StartCanvasAgentRunInput, signal?: AbortSignal) {
        if (this.disposed) throw new DOMException("Agent 控制器已销毁", "AbortError");
        if (this.active.has(input.sessionId)) throw new Error("当前会话仍有运行中的 Agent");
        const combined = combineSignals(this.lifecycleAbort.signal, signal);
        let created: Awaited<ReturnType<typeof createCanvasAgentRun>>;
        try {
            created = await createCanvasAgentRun(input.request, combined.signal);
        } finally {
            combined.cleanup();
        }
        if (this.disposed) return created;
        const state = createServerRunMessageState();
        const snapshotState = applyServerRunSnapshot(state, created.run);
        const binding = this.bindRun(input.sessionId, input.messageId, created.run.id, snapshotState);
        this.notify(binding, snapshotState, {
            runId: created.run.id,
            lastEventSeq: snapshotState.lastEventSeq,
            ...(created.run.thinkingLevel ? { thinkingLevel: created.run.thinkingLevel } : {}),
        });
        if (snapshotState.terminal) this.active.delete(input.sessionId);
        else this.subscribe(binding);
        return created;
    }

    /** 刷新页面/重新打开后恢复未终态 Run；返回是否接管了该会话。快照归属必须匹配当前项目与会话。 */
    async resumeSession(
        session: ApiCanvasAssistantSession,
        message: CanvasAssistantMessage,
        projectId: string,
        signal?: AbortSignal,
    ): Promise<boolean> {
        if (this.disposed || !session.runId) return false;
        if (this.active.has(session.id)) return true;
        const combined = combineSignals(this.lifecycleAbort.signal, signal);
        let snapshot: AgentRunSnapshot;
        try {
            snapshot = await getCanvasAgentRun(session.runId, combined.signal);
        } catch {
            return false;
        } finally {
            combined.cleanup();
        }
        if (this.disposed) return false;
        if (this.active.has(session.id)) return true;
        if (snapshot.id !== session.runId || snapshot.projectId !== projectId || snapshot.conversationId !== session.id) return false;
        const initial = this.restoreState(session, message, snapshot);
        if (this.isSnapshotTerminal(snapshot) && initial.lastEventSeq >= snapshot.latestEventSeq) {
            this.options.onUpdate({
                sessionId: session.id, messageId: message.id, runId: snapshot.id,
                patch: serverRunStateToMessagePatch(initial),
                sessionPatch: {
                    runId: undefined, lastEventSeq: 0,
                    ...(snapshot.thinkingLevel ? { thinkingLevel: snapshot.thinkingLevel } : {}),
                    ...(initial.contextUsage ? { contextUsage: initial.contextUsage } : {}),
                },
                terminal: true,
            });
            return true;
        }
        const binding = this.bindRun(session.id, message.id, snapshot.id, initial);
        this.notify(binding, initial, { runId: snapshot.id, lastEventSeq: initial.lastEventSeq, ...(snapshot.thinkingLevel ? { thinkingLevel: snapshot.thinkingLevel } : {}) });
        this.subscribe(binding);
        return true;
    }

    /**
     * 取消与清理 `session.runId` 的唯一权威收口：
     * - 无论本机是否存在活跃 `binding`，只要服务端返回终态快照，均通知状态树收敛并清空 `session.runId`；
     * - 失败或未终态时保持订阅等待核对，绝不盲目覆盖为假成功。
     */
    async cancel(sessionId: string, runId?: string, fallbackMessageId?: string): Promise<boolean> {
        const binding = this.active.get(sessionId);
        const targetRunId = binding?.runId || runId || "";
        if (!targetRunId) return false;
        const result = await cancelCanvasAgentRun(targetRunId);
        const terminal = this.isSnapshotTerminal(result.run);
        if (this.disposed) return terminal;
        if (!binding || this.active.get(sessionId) !== binding) {
            if (terminal) {
                // Detached 取消分支严禁以空状态重建全量 patch 抹空已有正文/时间线/工具卡，仅下发最小终态增量补丁。
                const terminalStatus: NonNullable<CanvasAssistantMessage["status"]> =
                    result.run.status === "failed" ? "error" : "success";
                const errorText = result.run.status === "failed"
                    ? canvasAgentUserErrorMessage({ code: result.run.errorCode, message: result.run.error || "" }, "Agent 执行失败")
                    : undefined;
                const patch: Partial<CanvasAssistantMessage> = {
                    status: terminalStatus,
                    error: errorText,
                    activity: undefined,
                    waitingCall: undefined,
                    ...(result.run.status === "completed" && result.run.finalText
                        ? {
                            text: result.run.finalText,
                            committedText: result.run.finalText,
                            committedSegments: [{ id: "__final__", text: result.run.finalText }],
                        }
                        : {}),
                    ...(result.run.status === "completed" && result.run.suggestions ? { suggestions: result.run.suggestions } : {}),
                    ...(result.run.projection?.mediaBatch ? { mediaBatch: result.run.projection.mediaBatch } : {}),
                };
                this.options.onUpdate({
                    sessionId,
                    messageId: fallbackMessageId || "",
                    runId: targetRunId,
                    patch,
                    sessionPatch: {
                        runId: undefined,
                        lastEventSeq: result.run.latestEventSeq,
                        ...(result.run.thinkingLevel ? { thinkingLevel: result.run.thinkingLevel } : {}),
                    },
                    terminal: true,
                });
            }
            return terminal;
        }
        this.cancelScheduledDeltaFlush(binding);
        binding.state = applyServerRunSnapshot(binding.state, result.run);
        if (terminal && !binding.state.terminal) {
            binding.state = applyServerRunTerminalSnapshot(binding.state, result.run);
        }
        this.notify(binding, binding.state, { runId: binding.state.terminal ? undefined : binding.runId, lastEventSeq: binding.state.lastEventSeq });
        if (!binding.state.terminal) return false;
        binding.finished = true;
        binding.abort.abort(new DOMException("Agent 已取消", "AbortError"));
        this.active.delete(sessionId);
        return true;
    }

    /** 仅中止本地订阅（页面卸载场景），不取消服务端 Run；重新打开后可继续订阅恢复。 */
    stopLocal(sessionId: string) {
        const binding = this.active.get(sessionId);
        if (!binding) return;
        this.cancelScheduledDeltaFlush(binding);
        binding.finished = true;
        binding.abort.abort(new DOMException("停止监听", "AbortError"));
        this.active.delete(sessionId);
    }

    dispose() {
        this.disposed = true;
        if (!this.lifecycleAbort.signal.aborted) {
            this.lifecycleAbort.abort(new DOMException("Agent 面板已卸载", "AbortError"));
        }
        for (const binding of this.active.values()) {
            this.cancelScheduledDeltaFlush(binding);
            binding.finished = true;
            binding.abort.abort(new DOMException("Agent 面板已卸载", "AbortError"));
        }
        this.active.clear();
    }

    private restoreState(session: ApiCanvasAssistantSession, message: CanvasAssistantMessage, snapshot: AgentRunSnapshot): ServerRunMessageState {
        const base = createServerRunMessageState({
            text: message.committedText ?? message.text ?? "",
            committedText: message.committedText ?? message.text ?? "",
            committedSegments: message.committedSegments,
            mediaBatch: message.mediaBatch,
            streamProgress: message.streamProgress,
            waitingCall: message.waitingCall,
            status: message.status || "thinking",
            error: message.error,
            activity: message.activity,
            diagnosticId: message.diagnosticId,
            toolEvents: message.toolEvents || [],
            activityTimeline: message.activityTimeline || [],
            memoryUpdates: message.memoryUpdates || [],
            protocolIssues: message.protocolIssues || [],
            contextUsage: session.contextUsage,
            runId: snapshot.id,
            lastEventSeq: session.lastEventSeq || 0,
            thinkingLevel: snapshot.thinkingLevel || session.thinkingLevel,
            runStatus: snapshot.status,
        });
        return applyServerRunSnapshot(base, snapshot);
    }

    private isSnapshotTerminal(snapshot: AgentRunSnapshot) {
        return snapshot.status === "completed" || snapshot.status === "failed" || snapshot.status === "cancelled";
    }

    private bindRun(sessionId: string, messageId: string, runId: string, state: ServerRunMessageState) {
        const binding: RunBinding = {
            runId, sessionId, messageId, state,
            abort: new AbortController(),
            subscription: Promise.resolve(),
            finished: false,
            deltaFlushTimer: null,
            lastDeltaNotifyAt: 0,
        };
        this.active.set(sessionId, binding);
        return binding;
    }

    /** 取消待触发的临时流式合帧任务，防止旧临时帧在权威事件或销毁之后倒灌。 */
    private cancelScheduledDeltaFlush(binding: RunBinding) {
        if (binding.deltaFlushTimer !== null) {
            clearTimeout(binding.deltaFlushTimer);
            binding.deltaFlushTimer = null;
        }
    }

    /** 将高频 `agent_delta` 按 32ms 节流窗口合并推送（首帧即时响应以保证低首字延迟，且不受后台标签页 rAF 暂停影响）。 */
    private scheduleDeltaNotify(binding: RunBinding) {
        const now = Date.now();
        const elapsed = now - binding.lastDeltaNotifyAt;
        const dispatch = () => {
            binding.deltaFlushTimer = null;
            if (this.disposed || binding.finished || this.active.get(binding.sessionId) !== binding) return;
            binding.lastDeltaNotifyAt = Date.now();
            this.notify(binding, binding.state, { runId: binding.runId, lastEventSeq: binding.state.lastEventSeq }, true);
        };
        if (elapsed >= EPHEMERAL_DELTA_FLUSH_INTERVAL_MS && binding.deltaFlushTimer === null) {
            dispatch();
            return;
        }
        if (binding.deltaFlushTimer !== null) return;
        const waitMs = Math.max(0, EPHEMERAL_DELTA_FLUSH_INTERVAL_MS - elapsed);
        binding.deltaFlushTimer = setTimeout(dispatch, waitMs);
    }

    private subscribe(binding: RunBinding) {
        const isStale = () => this.disposed || binding.finished || this.active.get(binding.sessionId) !== binding;
        const finishIfTerminal = () => {
            if (!binding.state.terminal) return;
            if (binding.finished) return;
            binding.finished = true;
            if (this.active.get(binding.sessionId) === binding) this.active.delete(binding.sessionId);
            binding.abort.abort(new DOMException("Run 已结束", "AbortError"));
        };
        binding.subscription = subscribeCanvasAgentRunEvents({
            runId: binding.runId,
            after: binding.state.lastEventSeq,
            signal: binding.abort.signal,
            onSnapshot: (snapshot) => {
                if (isStale()) return;
                this.cancelScheduledDeltaFlush(binding);
                binding.state = applyServerRunSnapshot(binding.state, snapshot);
                const patch: AgentRunSessionPatch = { runId: binding.runId };
                if (snapshot.thinkingLevel) patch.thinkingLevel = snapshot.thinkingLevel;
                this.notify(binding, binding.state, patch);
                if (snapshot.projection?.waitingCall || snapshot.status === "waiting_input" || snapshot.status === "waiting_approval" || this.isSnapshotTerminal(snapshot)) {
                    this.options.onInteractionChanged?.(this.interactionBinding(binding));
                }
                // 只有快照水位已由事件回放/同版本投影补齐后才直接收尾；否则继续从本地游标续放。
                if (this.isSnapshotTerminal(snapshot) && binding.state.lastEventSeq >= snapshot.latestEventSeq) finishIfTerminal();
            },
            onDelta: (delta) => {
                if (isStale()) return;
                const nextState = applyServerRunEphemeralDelta(binding.state, delta);
                if (nextState === binding.state) return;
                binding.state = nextState;
                this.scheduleDeltaNotify(binding);
            },
            onEvent: (event) => {
                if (isStale()) return;
                this.cancelScheduledDeltaFlush(binding);
                binding.state = applyServerRunEvent(binding.state, event);
                this.notify(binding, binding.state, { runId: binding.runId, lastEventSeq: binding.state.lastEventSeq });
                if (INTERACTION_EVENT_KINDS.has(event.kind)) this.options.onInteractionChanged?.(this.interactionBinding(binding));
                if (event.kind === "canvas_changed") {
                    this.options.onCanvasChanged?.(event.payload);
                }
                if (event.kind === "canvas_undone") {
                    if (this.options.onCanvasUndone) {
                        this.options.onCanvasUndone(event.payload);
                    } else if (this.options.onCanvasChanged) {
                        this.options.onCanvasChanged({
                            revision: event.payload.revision ?? 0,
                            projectId: event.payload.canvasId,
                            source: "agent_undo",
                        });
                    }
                }
                // 仅收到显式终态事件（run_completed/run_failed/run_cancelled）且追平已知快照水位时结束流；
                // run_status(completed/failed) 之后仍可能紧跟终态事件，终态之后也可能补放 canvas_undone。
                if (event.kind === "run_completed" || event.kind === "run_failed" || event.kind === "run_cancelled") {
                    if (binding.state.lastEventSeq >= (binding.state.snapshotWatermark ?? 0)) finishIfTerminal();
                } else if (event.kind === "canvas_undone" && binding.state.terminal && binding.state.lastEventSeq >= (binding.state.snapshotWatermark ?? 0)) {
                    finishIfTerminal();
                }
            },
            onInvalidEvent: (issue) => {
                if (isStale()) return;
                this.cancelScheduledDeltaFlush(binding);
                const wasTerminal = binding.state.terminal;
                const trustedNext = issue.kind !== "run_snapshot" && issue.sequence !== undefined && issue.sequence === binding.state.lastEventSeq + 1;
                binding.state = applyServerRunProtocolIssue(binding.state, issue, trustedNext);
                this.notify(binding, binding.state, { runId: binding.runId, lastEventSeq: binding.state.lastEventSeq });
                if (!wasTerminal && binding.state.terminal) finishIfTerminal();
            },
            onSequenceGap: () => {
                if (isStale()) return;
                this.cancelScheduledDeltaFlush(binding);
                this.notify(binding, binding.state, { runId: binding.runId, lastEventSeq: binding.state.lastEventSeq });
            },
        }).then(() => {
            if (this.disposed) return;
            if (binding.state.terminal && this.active.get(binding.sessionId) === binding) {
                this.cancelScheduledDeltaFlush(binding);
                binding.finished = true;
                this.active.delete(binding.sessionId);
            }
        }).catch((error: unknown) => {
            if (this.disposed || binding.abort.signal.aborted || isAbortError(error)) return;
            if (this.active.get(binding.sessionId) !== binding) return;
            this.cancelScheduledDeltaFlush(binding);
            binding.finished = true;
            this.active.delete(binding.sessionId);
            const message = canvasAgentUserErrorMessage(error, "Agent 事件订阅失败");
            const patch: Partial<CanvasAssistantMessage> = { status: "error", error: message, text: binding.state.text || message, activity: undefined };
            this.options.onUpdate({
                sessionId: binding.sessionId, messageId: binding.messageId, runId: binding.runId,
                patch, sessionPatch: { runId: undefined, lastEventSeq: binding.state.lastEventSeq }, terminal: true,
            });
        });
    }

    private interactionBinding(binding: RunBinding) {
        return { conversationId: binding.sessionId, runId: binding.runId, messageId: binding.messageId };
    }

    private notify(binding: RunBinding, state: ServerRunMessageState, sessionPatch: AgentRunSessionPatch, ephemeral = false) {
        const nextSessionPatch: AgentRunSessionPatch = { ...sessionPatch, contextUsage: state.contextUsage ?? null };
        if (state.terminal) nextSessionPatch.runId = undefined;
        this.options.onUpdate({
            sessionId: binding.sessionId,
            messageId: binding.messageId,
            runId: binding.runId,
            patch: { ...serverRunStateToMessagePatch(state), runId: binding.runId },
            sessionPatch: nextSessionPatch,
            terminal: state.terminal,
            ...(ephemeral ? { ephemeral: true } : {}),
        });
    }
}
