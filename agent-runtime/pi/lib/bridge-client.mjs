import {
    MAX_PENDING_EVENTS,
    MAX_VALIDATION_REPORTS,
    PROTOCOL_VERSION,
    combineSignals,
    isAbortError,
    setBoundedMap,
} from "./protocol.mjs";

// Bridge HTTP 协议错误：保留 status 与服务端业务码，用于识别不可伪造回执的致命态（401/403/409、stale_lease、run_closed）。
export class BridgeHttpError extends Error {
    constructor(status, code, message) {
        super(message || `Bridge HTTP ${status}`);
        this.name = "BridgeHttpError";
        this.status = status;
        this.code = code || `bridge_http_${status}`;
    }
}

// 鉴权失效、租约过期或 Run 已关闭时绝不能伪造工具回执继续跑，必须直接抛出终止进程。
export function isFatalBridgeHttpError(error) {
    if (!(error instanceof BridgeHttpError)) return false;
    return error.status === 401
        || error.status === 403
        || error.status === 409
        || error.code === "stale_lease"
        || error.code === "run_closed";
}

// 创建 Bridge HTTP 客户端、有界事件队列与有界校验去重缓存。
export function createBridgeClient({
    bridgeUrl,
    bearer,
    runId,
    eventPostTimeoutMs,
    eventFlushTimeoutMs,
    runAbortController,
}) {
    const bridgePost = async (endpoint, body, signal) => {
        const response = await fetch(`${bridgeUrl}${endpoint}`, {
            method: "POST",
            headers: { "Content-Type": "application/json", Authorization: `Bearer ${bearer}` },
            body: JSON.stringify(body),
            signal,
        });
        const payload = await response.json().catch(() => ({}));
        return { ok: response.ok, status: response.status, payload };
    };

    const forward = async (endpoint, body, signal) => {
        const result = await bridgePost(endpoint, body, signal);
        if (!result.ok) {
            const code = String(result.payload?.code || result.payload?.reason || `bridge_http_${result.status}`);
            const message = result.payload?.message || result.payload?.msg || `Bridge ${endpoint} HTTP ${result.status}`;
            throw new BridgeHttpError(result.status, code, message);
        }
        return result.payload;
    };

    // 事件队列：硬上限 MAX_PENDING_EVENTS（即使全为非 volatile 事件也强制淘汰队头防内存泄漏）；
    // flushEvents 超时时显式 abort 当前在途 /event 请求，杜绝悬空连接拖慢退出。
    const pendingEvents = [];
    let drainingEvents = null;
    let activeEventAbortController = null;
    const isVolatileEvent = (event) => event?.type === "message_update";

    const drainEventQueue = () => {
        if (drainingEvents) return drainingEvents;
        drainingEvents = (async () => {
            while (pendingEvents.length > 0) {
                const nextEvent = pendingEvents.shift();
                const attemptAbort = new AbortController();
                activeEventAbortController = attemptAbort;
                const signal = combineSignals(attemptAbort.signal, AbortSignal.timeout(eventPostTimeoutMs));
                try {
                    await bridgePost(
                        "/event",
                        { protocolVersion: PROTOCOL_VERSION, runId, event: nextEvent },
                        signal,
                    ).catch(() => undefined);
                } finally {
                    if (activeEventAbortController === attemptAbort) {
                        activeEventAbortController = null;
                    }
                }
            }
        })().finally(() => {
            drainingEvents = null;
            if (pendingEvents.length > 0) drainEventQueue();
        });
        return drainingEvents;
    };

    const sendEvent = (event) => {
        if (!event || typeof event !== "object") return;
        // session_snapshot 统一仅走权威 stdout 通道，不再双发 /event。
        if (event.type === "session_snapshot") return;
        if (event.type === "context_usage") {
            const existingIdx = pendingEvents.findIndex((item) => item?.type === "context_usage" && item.scope === event.scope);
            if (existingIdx >= 0) {
                pendingEvents[existingIdx] = event;
                drainEventQueue();
                return;
            }
        }
        if (pendingEvents.length >= MAX_PENDING_EVENTS) {
            if (isVolatileEvent(event)) return;
            const dropIdx = pendingEvents.findIndex((item) => isVolatileEvent(item));
            if (dropIdx >= 0) {
                pendingEvents.splice(dropIdx, 1);
            } else {
                // 非 volatile 事件占满队列时仍强制淘汰队头，严格执行硬上限背压。
                pendingEvents.shift();
            }
        }
        pendingEvents.push(event);
        drainEventQueue();
    };

    const flushEvents = async () => {
        if (!drainingEvents && pendingEvents.length === 0) return;
        const drain = drainEventQueue();
        let timer = null;
        const timeout = new Promise((resolve) => {
            timer = setTimeout(() => {
                pendingEvents.length = 0;
                if (activeEventAbortController) {
                    activeEventAbortController.abort(new DOMException("事件刷盘超时", "AbortError"));
                }
                resolve();
            }, eventFlushTimeoutMs);
            timer.unref?.();
        });
        try {
            await Promise.race([drain, timeout]);
        } finally {
            if (timer) clearTimeout(timer);
        }
    };

    // 有界 /tool-validation 报告缓存（上限 MAX_VALIDATION_REPORTS），避免重复上报同一坏参数调用。
    const validationReports = new Map();
    const reportValidationFailure = async (tool, toolCallId, params, issues, meta, signal) => {
        const activeSignal = combineSignals(signal, runAbortController.signal);
        if (activeSignal?.aborted) throw new DOMException("工具校验已取消", "AbortError");
        const invalidMeta = meta && meta.argumentsError ? meta : null;
        const argsJson = invalidMeta
            ? `invalid:${invalidMeta.argumentsError}:${invalidMeta.argumentsDigest}`
            : JSON.stringify(params ?? {});
        const cacheKey = String(toolCallId);
        const cached = validationReports.get(cacheKey);
        if (cached && cached.name === tool.name && cached.argsJson === argsJson) return cached.payload;

        const first = issues[0] || {};
        const requestBody = {
            protocolVersion: PROTOCOL_VERSION,
            runId,
            callId: toolCallId,
            name: tool.name,
            code: "tool_validation_failed",
            message: first.field ? `${first.field}：${first.issue || "invalid_arguments"}` : (first.issue || "工具参数校验失败"),
            issues: issues.map((item) => ({
                field: String(item.field || ""),
                issue: String(item.issue || "invalid_arguments"),
                expected: String(item.expected || ""),
                guidance: String(item.guidance || ""),
            })),
        };
        if (invalidMeta) {
            // 上游参数解析失败不得作为合法空对象发送；只回报稳定错误类型、摘要与原 callId 以回放预写回执。
            requestBody.argumentsError = invalidMeta.argumentsError;
            requestBody.argumentsDigest = invalidMeta.argumentsDigest;
        } else {
            requestBody.arguments = params ?? {};
        }

        let payload;
        try {
            payload = await forward("/tool-validation", requestBody, activeSignal);
        } catch (error) {
            if (isAbortError(error, activeSignal) || isFatalBridgeHttpError(error)) throw error;
            const message = error instanceof Error ? error.message : String(error);
            const details = {
                ok: false, code: "tool_validation_failed", reason: "invalid_tool_arguments", taskSubmitted: false,
                errorClass: "invalid_arguments", errorClassLabel: "参数错误",
                retryable: false, requiredAction: "fix_arguments",
                field: first.field || "", issue: first.issue || "invalid_arguments",
                expected: first.expected || "", guidance: first.guidance || "",
                callId: toolCallId,
                message: first.field ? `${first.field}：${first.issue}` : message,
            };
            payload = { content: [{ type: "text", text: JSON.stringify(details) }], details, isError: true };
        }
        setBoundedMap(validationReports, cacheKey, { name: tool.name, argsJson, payload }, MAX_VALIDATION_REPORTS);
        return payload;
    };

    return {
        bridgePost,
        forward,
        sendEvent,
        flushEvents,
        reportValidationFailure,
        pendingEventCount: () => pendingEvents.length,
        validationReportCount: () => validationReports.size,
    };
}
