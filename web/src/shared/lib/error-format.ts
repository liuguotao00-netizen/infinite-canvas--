/** 属于管理/系统内部配置或服务端故障的 reason，前端统一向用户附带错误编号方便管理员排障。 */
const MASKED_DIAGNOSTIC_REASONS = new Set([
    "internal",
    "service_config_error",
    "model_price_not_configured",
    "model_route_unavailable",
    "invalid_model_selection",
    "resource_access_failed",
]);

type DiagnosticErrorLike = {
    status?: unknown;
    reason?: unknown;
    requestId?: unknown;
};

/** 若错误属于服务端故障或管理配置脱敏错误且携带 requestId，则在消息末尾附加错误编号。 */
export function formatErrorWithRequestId(message: string, error: unknown): string {
    if (!message || message.includes("错误编号")) return message;
    if (!error || typeof error !== "object") return message;
    const candidate = error as DiagnosticErrorLike;
    const requestId = typeof candidate.requestId === "string" ? candidate.requestId.trim() : "";
    if (!requestId) return message;
    const status = typeof candidate.status === "number" ? candidate.status : 0;
    const reason = typeof candidate.reason === "string" ? candidate.reason.trim() : "";
    const shouldAttach = status >= 500 || (reason ? MASKED_DIAGNOSTIC_REASONS.has(reason) : false);
    return shouldAttach ? `${message}（错误编号：${requestId}）` : message;
}
