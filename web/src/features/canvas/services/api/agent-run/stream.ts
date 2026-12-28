import type { EventSourceMessage } from "eventsource-parser";
import pRetry, { AbortError as PRetryAbortError } from "p-retry";

import { ApiError, apiBaseURL, createAbortError, isAbortError } from "@/shared/api/client";
import { consumeSSEStream } from "@/shared/api/sse-stream";
import type { CanvasAgentProtocolIssue } from "@/shared/types/canvas-agent";

import { parseAgentEphemeralDelta, parseAgentRunEvent, parseAgentRunSnapshot } from "./schemas";
import {
    isAgentRunTerminalStatus,
    type AgentEphemeralDelta,
    type AgentRunEvent,
    type AgentRunEventKind,
    type AgentRunSnapshot,
} from "./types";

const TERMINAL_EVENT_KINDS = new Set<AgentRunEventKind>(["run_completed", "run_failed", "run_cancelled"]);

const isRecord = (value: unknown): value is Record<string, unknown> =>
    Boolean(value) && typeof value === "object" && !Array.isArray(value);

type RetryableStreamError = ApiError & { retryAfterMs?: number };

function parseRetryAfterMs(header: string | null): number | undefined {
    const value = (header || "").trim();
    if (!value) return undefined;
    const seconds = Number(value);
    if (Number.isFinite(seconds) && seconds >= 0) return Math.min(seconds * 1000, 60_000);
    const date = Date.parse(value);
    if (Number.isFinite(date)) return Math.min(Math.max(0, date - Date.now()), 60_000);
    return undefined;
}

function waitForRetryDelay(delayMs: number, signal?: AbortSignal): Promise<void> {
    if (delayMs <= 0) return Promise.resolve();
    if (signal?.aborted) return Promise.reject(createAbortError());
    return new Promise((resolve, reject) => {
        const timer = setTimeout(() => {
            signal?.removeEventListener("abort", onAbort);
            resolve();
        }, delayMs);
        const onAbort = () => {
            clearTimeout(timer);
            reject(createAbortError());
        };
        signal?.addEventListener("abort", onAbort, { once: true });
    });
}

type SubscribeCanvasAgentRunInput = {
    runId: string;
    after?: number;
    signal?: AbortSignal;
    onSnapshot?: (snapshot: AgentRunSnapshot) => void;
    onEvent?: (event: AgentRunEvent) => void;
    /** 临时流式增量（event: agent_delta）：不落 PG、不推进持久化游标，由权威 message_end 原子收敛。 */
    onDelta?: (delta: AgentEphemeralDelta) => void;
    /** 未知/损坏/旧协议事件显式上报待核对，不静默丢弃。 */
    onInvalidEvent?: (issue: CanvasAgentProtocolIssue) => void;
    /** 事件序列出现缺口时触发回读；游标不越过缺口。 */
    onSequenceGap?: (gap: { expected: number; received: number }) => void;
};

/** 订阅服务端 Run 事件流：Last-Event-ID/after 游标续放 + agent_delta 零游标直推 + 缺口回读 + p-retry 指数退避重连，终态停止。 */
export async function subscribeCanvasAgentRunEvents(input: SubscribeCanvasAgentRunInput): Promise<void> {
    let cursor = Math.max(0, input.after || 0);
    let projectionWatermark = 0;
    let latestSnapshotSeq = 0;
    let terminalEventSeq: number | null = null;
    const runOnce = async () => {
        if (input.signal?.aborted) throw new PRetryAbortError(createAbortError());
        const query = cursor > 0 ? `?after=${cursor}` : "";
        let completed = false;
        await consumeSSEStream(`${apiBaseURL}/agent/runs/${encodeURIComponent(input.runId)}/events${query}`, {
            signal: input.signal,
            headers: cursor > 0 ? { "Last-Event-ID": String(cursor) } : undefined,
            shouldStop: () => completed,
            onResponseError: async (response) => {
                let message = `订阅 Agent 事件失败（HTTP ${response.status}）`;
                try {
                    const payload = (await response.json()) as { msg?: string; message?: string };
                    message = payload.msg || payload.message || message;
                } catch {
                    /* 非 JSON 错误体 */
                }
                const apiError = new ApiError(message, response.status) as RetryableStreamError;
                if (response.status === 429 || response.status === 503) {
                    const retryAfterMs = parseRetryAfterMs(response.headers.get("retry-after"));
                    if (retryAfterMs !== undefined) apiError.retryAfterMs = retryAfterMs;
                }
                return apiError;
            },
            onEvent: (message: EventSourceMessage) => {
                if (!message.data) return;
                if (message.event === "agent_delta") {
                    // 临时流式增量：校验结构与 Run 归属后立即派发，绝不推进持久化 cursor。
                    let raw: unknown;
                    try {
                        raw = JSON.parse(message.data);
                    } catch {
                        return;
                    }
                    const parsed = parseAgentEphemeralDelta(raw);
                    if (!parsed.ok || parsed.delta.runId !== input.runId) return;
                    if (parsed.delta.delta.length > 0) {
                        input.onDelta?.(parsed.delta);
                    }
                    return;
                }
                if (message.event === "run_snapshot") {
                    let raw: unknown;
                    try {
                        raw = JSON.parse(message.data);
                    } catch {
                        input.onInvalidEvent?.({ code: "invalid_snapshot", message: "Run 快照不是有效 JSON" });
                        return;
                    }
                    const parsed = parseAgentRunSnapshot(raw);
                    if (!parsed.ok) {
                        input.onInvalidEvent?.(parsed.issue);
                        return;
                    }
                    const snapshot = parsed.snapshot;
                    if (snapshot.id && snapshot.id !== input.runId) {
                        input.onInvalidEvent?.({ code: "invalid_snapshot", message: "Run 快照身份与当前连接不一致" });
                        return;
                    }
                    if (snapshot.latestEventSeq > latestSnapshotSeq) {
                        latestSnapshotSeq = snapshot.latestEventSeq;
                    }
                    if (snapshot.projection && snapshot.projection.eventWatermark > projectionWatermark) {
                        projectionWatermark = snapshot.projection.eventWatermark;
                    }
                    // 只有终态水位已被当前连续游标完全消费才停止；先到的终态快照不阻止续放剩余正文。
                    if (isAgentRunTerminalStatus(snapshot.status) && snapshot.latestEventSeq <= cursor) {
                        completed = true;
                    }
                    input.onSnapshot?.(snapshot);
                    return;
                }
                if (message.event !== "agent_event") return;
                let raw: unknown;
                try {
                    raw = JSON.parse(message.data);
                } catch {
                    input.onInvalidEvent?.({ code: "invalid_event", message: "Agent 事件不是有效 JSON" });
                    return;
                }
                // 身份或序号不可信时绝不跳号；只有确认属于当前 Run 且紧邻游标的坏事件才同步游标。
                if (!isRecord(raw) || raw.runId !== input.runId) {
                    input.onInvalidEvent?.({ code: "invalid_event", message: "Agent 事件身份与当前 Run 不一致，未推进游标" });
                    return;
                }
                const parsed = parseAgentRunEvent(raw);
                if (!parsed.ok) {
                    const issue = parsed.issue;
                    if (issue.sequence !== undefined && Number.isSafeInteger(issue.sequence) && issue.sequence === cursor + 1) {
                        cursor = issue.sequence;
                    }
                    input.onInvalidEvent?.(issue);
                    return;
                }
                const event = parsed.event;
                if (event.sequence <= cursor) return;
                // 若服务端以已收到的 snapshot.projection.eventWatermark 为基线续发事件，同步推进本地游标而不触发虚假缺口重连；
                // 若服务端仍从 cursor+1 连续回放正文/思考，则保留连续消费不跳号。
                if (event.sequence > cursor + 1 && projectionWatermark > cursor && event.sequence === projectionWatermark + 1) {
                    cursor = projectionWatermark;
                }
                if (event.sequence > cursor + 1) {
                    // 序列缺口：先把事件交给归约器缓冲，游标保持不动并中断当前流，回读补齐缺口。
                    input.onEvent?.(event);
                    input.onSequenceGap?.({ expected: cursor + 1, received: event.sequence });
                    throw new Error(`Agent 事件存在序列缺口：期望 ${cursor + 1}，收到 ${event.sequence}`);
                }
                cursor = event.sequence;
                if (TERMINAL_EVENT_KINDS.has(event.kind)) terminalEventSeq = event.sequence;
                input.onEvent?.(event);
                if (terminalEventSeq !== null && cursor >= Math.max(terminalEventSeq, latestSnapshotSeq)) {
                    completed = true;
                }
            },
        });
        if (completed || input.signal?.aborted) return;
        throw new Error("Agent 事件流已断开，正在重连");
    };
    try {
        await pRetry(runOnce, {
            retries: 1000,
            factor: 2,
            minTimeout: 500,
            maxTimeout: 15_000,
            signal: input.signal,
            shouldRetry: ({ error }) => {
                if (input.signal?.aborted || isAbortError(error)) return false;
                if (error instanceof ApiError) return error.retryable;
                return true;
            },
            onFailedAttempt: async ({ error, retryDelay }) => {
                if (input.signal?.aborted || isAbortError(error)) {
                    throw new PRetryAbortError(input.signal?.reason instanceof Error ? input.signal.reason : createAbortError());
                }
                if (error instanceof ApiError && !error.retryable) {
                    // 400/401/403/404/410 等永久错误立即停止重连；响应已明确结束，不属于短暂断线。
                    throw new PRetryAbortError(error);
                }
                const retryAfterMs = error instanceof ApiError ? (error as RetryableStreamError).retryAfterMs : undefined;
                if (typeof retryAfterMs === "number") {
                    try {
                        await waitForRetryDelay(Math.max(0, retryAfterMs - retryDelay), input.signal);
                    } catch {
                        throw new PRetryAbortError(input.signal?.reason instanceof Error ? input.signal.reason : createAbortError());
                    }
                }
            },
        });
    } catch (error) {
        if (input.signal?.aborted) throw createAbortError();
        if (error instanceof PRetryAbortError) {
            throw error.originalError instanceof Error ? error.originalError : error;
        }
        if (isAbortError(error)) throw createAbortError();
        throw error;
    }
}
