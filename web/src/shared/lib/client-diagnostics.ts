import { apiPost, isAbortError, registerRequestDiagnosticReporter } from "@/shared/api/client";

/**
 * 共享客户端诊断环缓与全栈上报/导出闭环（位于 shared/lib，严禁反向依赖任何 feature）：
 * - 维护 300 条 FIFO 内存环形缓冲，记录运行时异常、慢请求/请求失败、同步状态与画布节点隔离事件；
 * - 强制剥离 URL query / userinfo、脱敏凭据片段并将 detail / stack 截断至 1500 字符，不采集正文/Cookie/密码/prompt；
 * - 支持离线 JSON 下载与 POST /api/v1/diagnostics/client-reports 一键上报后台。
 */

export const MAX_DIAGNOSTIC_EVENTS = 300;
const MAX_DIAGNOSTIC_DETAIL_LENGTH = 1500;
const MAX_DIAGNOSTIC_MESSAGE_LENGTH = 500;
const MAX_DIAGNOSTIC_SUBMIT_BYTES = 60 * 1024;
const MAX_CONTEXT_DEPTH = 5;
const MAX_CONTEXT_KEYS = 48;

export type ClientDiagnosticLevel = "info" | "warning" | "error";
export type ClientDiagnosticCategory = "runtime" | "request" | "sync" | "canvas";

export type ClientDiagnosticEvent = {
    id: string;
    timestamp: string;
    level: ClientDiagnosticLevel;
    category: ClientDiagnosticCategory;
    code?: string;
    message: string;
    route?: string;
    httpStatus?: number;
    durationMs?: number;
    requestId?: string;
    projectId?: string;
    nodeId?: string;
    detail?: string;
};

type ClientDiagnosticEventInput = Omit<ClientDiagnosticEvent, "id" | "timestamp"> & {
    id?: string;
    timestamp?: string;
};

type ClientDiagnosticReportExtra = {
    projectId?: string;
    route?: string;
    summary?: string;
    context?: Record<string, unknown>;
    events?: ClientDiagnosticEvent[];
};

type ClientDiagnosticSubmitInput = ClientDiagnosticReportExtra & {
    signal?: AbortSignal;
};

type ClientDiagnosticReportPayload = {
    projectId?: string;
    route?: string;
    summary?: string;
    userAgent?: string;
    context?: Record<string, unknown>;
    events: ClientDiagnosticEvent[];
};

type ClientDiagnosticSubmitResult = {
    id: string;
    fingerprint: string;
    createdAt: string;
};

const ABSOLUTE_URL_PATTERN = /https?:\/\/[^\s"'<>)\]]+/gi;
const RELATIVE_QUERY_PATTERN = /(^|[\s"'(\[=:])(\/[A-Za-z0-9_./:-]+)[?#][^\s"'<>)\]]+/g;
const BEARER_PATTERN = /\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{6,}/gi;
const SECRET_KV_PATTERN = /\b(authorization|proxy-authorization|cookie|set-cookie|x-api-key|api[_-]?key|apikey|secret[_-]?key|secret|session[_-]?token|access[_-]?token|refresh[_-]?token|id[_-]?token|password|passwd|token|signature|private[_-]?key)\s*([:=])\s*("[^"]*"|'[^']*'|[^\s,;&'"}\])]+)/gi;
const SECRET_KEY_PATTERN = /(?:authorization|cookie|api[_-]?key|apikey|token|secret|password|passwd|signature|private[_-]?key|credential|prompt|requestbody|responsebody)/i;

let eventsSnapshot: readonly ClientDiagnosticEvent[] = [];
const listeners = new Set<() => void>();
let eventSequence = 0;
let initialized = false;
let cleanupListeners: (() => void) | null = null;

function truncateText(text: string, maxLength: number): string {
    if (text.length <= maxLength) return text;
    return `${text.slice(0, Math.max(0, maxLength - 1))}…`;
}

/** 剥离 URL 中的 userinfo、query 参数与 hash fragment，防止泄露临时签名或凭据。 */
export function sanitizeDiagnosticUrl(raw?: string): string {
    if (!raw) return "";
    const trimmed = raw.trim();
    if (!trimmed) return "";
    if (/^https?:\/\//i.test(trimmed)) {
        try {
            const parsed = new URL(trimmed);
            parsed.username = "";
            parsed.password = "";
            parsed.search = "";
            parsed.hash = "";
            return parsed.toString();
        } catch {
            // 非规范绝对 URL 走兜底剥离
            const withoutAuth = trimmed.replace(/^(https?:\/\/)[^/@\s]+@/i, "$1");
            const cut = withoutAuth.search(/[?#]/);
            return cut >= 0 ? withoutAuth.slice(0, cut) : withoutAuth;
        }
    }
    const cut = trimmed.search(/[?#]/);
    return cut >= 0 ? trimmed.slice(0, cut) : trimmed;
}

function sanitizeDiagnosticText(raw: string | undefined, maxLength: number): string {
    if (!raw) return "";
    let cleaned = raw.trim();
    if (!cleaned) return "";
    cleaned = cleaned.replace(ABSOLUTE_URL_PATTERN, (matched) => sanitizeDiagnosticUrl(matched));
    cleaned = cleaned.replace(RELATIVE_QUERY_PATTERN, "$1$2");
    cleaned = cleaned.replace(BEARER_PATTERN, "$1 [REDACTED]");
    cleaned = cleaned.replace(SECRET_KV_PATTERN, "$1$2[REDACTED]");
    return truncateText(cleaned, maxLength);
}

function sanitizeContextValue(value: unknown, depth: number): unknown {
    if (value == null) return value;
    if (depth >= MAX_CONTEXT_DEPTH) return "[truncated]";
    if (typeof value === "string") return sanitizeDiagnosticText(value, MAX_DIAGNOSTIC_MESSAGE_LENGTH);
    if (typeof value === "number") return Number.isFinite(value) ? value : undefined;
    if (typeof value === "boolean") return value;
    if (Array.isArray(value)) {
        return value.slice(0, 30).map((item) => sanitizeContextValue(item, depth + 1));
    }
    if (typeof value === "object") {
        const result: Record<string, unknown> = {};
        let count = 0;
        for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
            if (count >= MAX_CONTEXT_KEYS) break;
            const cleanKey = key.trim().slice(0, 64);
            if (!cleanKey) continue;
            count += 1;
            if (SECRET_KEY_PATTERN.test(cleanKey)) {
                result[cleanKey] = "[REDACTED]";
                continue;
            }
            result[cleanKey] = sanitizeContextValue(item, depth + 1);
        }
        return result;
    }
    return sanitizeDiagnosticText(String(value), MAX_DIAGNOSTIC_MESSAGE_LENGTH);
}

function sanitizeDiagnosticContext(raw?: Record<string, unknown>): Record<string, unknown> | undefined {
    if (!raw) return undefined;
    const cleaned = sanitizeContextValue(raw, 0) as Record<string, unknown>;
    return Object.keys(cleaned).length > 0 ? cleaned : undefined;
}

function currentRoutePath(): string {
    if (typeof window === "undefined" || !window.location) return "";
    return sanitizeDiagnosticUrl(window.location.pathname || "/");
}

function nextEventId(): string {
    eventSequence += 1;
    return `cd_${Date.now().toString(36)}_${eventSequence.toString(36)}`;
}

function normalizeEvent(input: ClientDiagnosticEventInput): ClientDiagnosticEvent {
    const route = sanitizeDiagnosticUrl(input.route || currentRoutePath()) || undefined;
    const detail = sanitizeDiagnosticText(input.detail, MAX_DIAGNOSTIC_DETAIL_LENGTH) || undefined;
    const code = sanitizeDiagnosticText(input.code, 64) || undefined;
    const message = sanitizeDiagnosticText(input.message, MAX_DIAGNOSTIC_MESSAGE_LENGTH) || "客户端事件";
    const httpStatus = typeof input.httpStatus === "number" && Number.isFinite(input.httpStatus) && input.httpStatus >= 0 && input.httpStatus <= 999 ? Math.round(input.httpStatus) : undefined;
    const durationMs = typeof input.durationMs === "number" && Number.isFinite(input.durationMs) && input.durationMs >= 0 ? Math.round(input.durationMs) : undefined;
    const requestId = input.requestId?.trim().slice(0, 96) || undefined;
    const projectId = input.projectId?.trim().slice(0, 64) || undefined;
    const nodeId = input.nodeId?.trim().slice(0, 64) || undefined;

    return {
        id: input.id?.trim().slice(0, 64) || nextEventId(),
        timestamp: input.timestamp?.trim().slice(0, 64) || new Date().toISOString(),
        level: input.level,
        category: input.category,
        ...(code ? { code } : {}),
        message,
        ...(route ? { route } : {}),
        ...(httpStatus !== undefined ? { httpStatus } : {}),
        ...(durationMs !== undefined ? { durationMs } : {}),
        ...(requestId ? { requestId } : {}),
        ...(projectId ? { projectId } : {}),
        ...(nodeId ? { nodeId } : {}),
        ...(detail ? { detail } : {}),
    };
}

function notifyListeners() {
    for (const listener of listeners) {
        try {
            listener();
        } catch {
            // 忽略单个订阅方异常，避免打断其他订阅方。
        }
    }
}

/** 写入一条结构化诊断事件至 300 条 FIFO 环形缓冲并通知订阅方。 */
export function recordClientDiagnostic(input: ClientDiagnosticEventInput): ClientDiagnosticEvent {
    const event = normalizeEvent(input);
    const next = eventsSnapshot.length >= MAX_DIAGNOSTIC_EVENTS
        ? [...eventsSnapshot.slice(eventsSnapshot.length - MAX_DIAGNOSTIC_EVENTS + 1), event]
        : [...eventsSnapshot, event];
    eventsSnapshot = next;
    notifyListeners();
    return event;
}

/** 返回当前诊断事件的只读快照（引用随变更更新，兼容 useSyncExternalStore）。 */
export function listClientDiagnostics(): readonly ClientDiagnosticEvent[] {
    return eventsSnapshot;
}

/** 订阅诊断环缓变化，返回取消订阅函数。 */
export function subscribeClientDiagnostics(listener: () => void): () => void {
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
}

/** 清空内存诊断缓冲。 */
export function clearClientDiagnostics(): void {
    if (eventsSnapshot.length === 0) return;
    eventsSnapshot = [];
    notifyListeners();
}

/**
 * 幂等初始化全局客户端诊断采集：
 * - 向 shared/api/client 注册请求错误与慢请求钩子；
 * - 监听 window.error 与 window.unhandledrejection 捕获未处理运行时异常。
 */
export function initializeClientDiagnostics(): () => void {
    if (initialized && cleanupListeners) return cleanupListeners;
    initialized = true;

    registerRequestDiagnosticReporter((event) => {
        recordClientDiagnostic({
            level: event.level,
            category: "request",
            code: event.code,
            message: event.message,
            route: event.route,
            httpStatus: event.httpStatus,
            durationMs: event.durationMs,
            requestId: event.requestId,
            detail: event.detail,
        });
    });

    const handleWindowError = (event: ErrorEvent) => {
        const err = event.error instanceof Error ? event.error : null;
        const locationInfo = event.filename
            ? `${sanitizeDiagnosticUrl(event.filename)}:${event.lineno || 0}:${event.colno || 0}`
            : "";
        const detail = [err?.stack, locationInfo].filter(Boolean).join("\n");
        recordClientDiagnostic({
            level: "error",
            category: "runtime",
            code: "window_error",
            message: err?.message || event.message || "未捕获的窗口运行时错误",
            route: currentRoutePath(),
            detail,
        });
    };

    const handleUnhandledRejection = (event: PromiseRejectionEvent) => {
        const reason = event.reason;
        if (isAbortError(reason)) return;
        const err = reason instanceof Error ? reason : null;
        const message = err?.message || (typeof reason === "string" ? reason : "未处理的 Promise 拒绝");
        recordClientDiagnostic({
            level: "error",
            category: "runtime",
            code: "unhandled_rejection",
            message,
            route: currentRoutePath(),
            detail: err?.stack || (reason && typeof reason !== "string" ? String(reason) : undefined),
        });
    };

    if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
        window.addEventListener("error", handleWindowError);
        window.addEventListener("unhandledrejection", handleUnhandledRejection);
    }

    cleanupListeners = () => {
        initialized = false;
        cleanupListeners = null;
        registerRequestDiagnosticReporter(null);
        if (typeof window !== "undefined" && typeof window.removeEventListener === "function") {
            window.removeEventListener("error", handleWindowError);
            window.removeEventListener("unhandledrejection", handleUnhandledRejection);
        }
    };

    return cleanupListeners;
}

function collectDefaultEnvironmentContext(): Record<string, unknown> {
    const context: Record<string, unknown> = {
        exportedAt: new Date().toISOString(),
    };
    if (typeof navigator !== "undefined") {
        context.online = navigator.onLine;
        if (navigator.language) context.language = navigator.language;
    }
    if (typeof window !== "undefined") {
        context.viewport = `${window.innerWidth}x${window.innerHeight}`;
    }
    return context;
}

/** 构造与后端 CreateClientDiagnosticReportRequest 精确对齐的脱敏诊断报告。 */
export function buildClientDiagnosticsReport(extra?: ClientDiagnosticReportExtra): ClientDiagnosticReportPayload {
    const sourceEvents = extra?.events ?? eventsSnapshot;
    const events = sourceEvents.slice(-MAX_DIAGNOSTIC_EVENTS).map((event) => normalizeEvent(event));
    const route = sanitizeDiagnosticUrl(extra?.route || currentRoutePath()) || undefined;
    const projectId = extra?.projectId?.trim().slice(0, 64) || undefined;
    const primaryError = events.find((event) => event.level === "error") ?? events.find((event) => event.level === "warning");
    const summary = sanitizeDiagnosticText(extra?.summary || primaryError?.message || "客户端诊断报告", 255) || "客户端诊断报告";
    const userAgent = typeof navigator !== "undefined" && navigator.userAgent
        ? sanitizeDiagnosticText(navigator.userAgent, 512)
        : undefined;
    const context = sanitizeDiagnosticContext({
        ...collectDefaultEnvironmentContext(),
        ...(extra?.context || {}),
    });

    return {
        ...(projectId ? { projectId } : {}),
        ...(route ? { route } : {}),
        summary,
        ...(userAgent ? { userAgent } : {}),
        ...(context ? { context } : {}),
        events,
    };
}

function utf8ByteLength(text: string): number {
    if (typeof TextEncoder !== "undefined") {
        return new TextEncoder().encode(text).length;
    }
    return text.length * 2;
}

function fitDiagnosticPayloadWithinLimit(payload: ClientDiagnosticReportPayload): ClientDiagnosticReportPayload {
    if (utf8ByteLength(JSON.stringify(payload)) <= MAX_DIAGNOSTIC_SUBMIT_BYTES) return payload;
    // 优先裁剪较旧 info 事件，尽量保留 error/warning 事件。
    let events = payload.events.filter((event) => event.level !== "info");
    let candidate: ClientDiagnosticReportPayload = { ...payload, events };
    if (utf8ByteLength(JSON.stringify(candidate)) <= MAX_DIAGNOSTIC_SUBMIT_BYTES) return candidate;
    // 仍超限时保留最新事件尾部窗口。
    while (events.length > 0 && utf8ByteLength(JSON.stringify(candidate)) > MAX_DIAGNOSTIC_SUBMIT_BYTES) {
        events = events.slice(Math.max(1, Math.floor(events.length / 4)));
        candidate = { ...payload, events };
    }
    if (utf8ByteLength(JSON.stringify(candidate)) <= MAX_DIAGNOSTIC_SUBMIT_BYTES) return candidate;
    return { ...candidate, context: { truncated: true } };
}

/** 导出脱敏客户端诊断报告为本地 JSON 文件，并在触发下载后立即释放 ObjectURL。 */
export function downloadClientDiagnosticsReport(extra?: ClientDiagnosticReportExtra): void {
    const report = buildClientDiagnosticsReport(extra);
    const timestamp = new Date().toISOString().replace(/[:.]/g, "-");
    const filename = `mfncanvas-diagnostics-${timestamp}.json`;
    const blob = new Blob([JSON.stringify(report, null, 2)], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    try {
        const link = document.createElement("a");
        link.href = url;
        link.download = filename;
        link.rel = "noopener";
        document.body.appendChild(link);
        link.click();
        link.remove();
    } finally {
        URL.revokeObjectURL(url);
    }
}

/** 将脱敏诊断报告提交至后端 POST /api/v1/diagnostics/client-reports 并返回报告编号与故障指纹。 */
export async function submitClientDiagnosticsReport(input?: ClientDiagnosticSubmitInput): Promise<ClientDiagnosticSubmitResult> {
    const report = fitDiagnosticPayloadWithinLimit(buildClientDiagnosticsReport(input));
    return apiPost<ClientDiagnosticSubmitResult>("/api/v1/diagnostics/client-reports", report, input?.signal);
}
