/** 规范取消错误：对外统一为 AbortError/“请求已取消”，避免暴露浏览器原始 signal reason 文案。 */
export function createAbortError(): DOMException {
    return new DOMException("请求已取消", "AbortError");
}

/** 识别 AbortSignal 取消与服务端 HTTP 499 / client_canceled：覆盖 DOMException、Error、ApiError、CancelledError、包装 cause/originalError 与字符串形态。 */
export function isAbortError(error: unknown): boolean {
    const visit = (value: unknown, depth: number): boolean => {
        if (value == null || depth > 3) return false;
        if (typeof value === "string") {
            const text = value.toLowerCase();
            return text.includes("signal is aborted") || text.includes("the operation was aborted") || text.includes("请求已取消") || text.includes("aborterror");
        }
        if (typeof value !== "object") return false;
        const candidate = value as { name?: unknown; code?: unknown; status?: unknown; reason?: unknown; message?: unknown; cause?: unknown; originalError?: unknown };
        if (candidate.name === "TimeoutError") return false;
        if (candidate.name === "AbortError" || candidate.name === "CancelledError") return true;
        if (candidate.status === 499 || candidate.reason === "client_canceled") return true;
        if (candidate.code === 20 || candidate.code === "ABORT_ERR" || candidate.code === "ERR_CANCELED") return true;
        if (typeof candidate.message === "string") {
            const text = candidate.message.toLowerCase();
            if (text.includes("signal is aborted") || text.includes("the operation was aborted") || text.includes("请求已取消") || text.includes("aborterror")) return true;
        }
        return visit(candidate.cause, depth + 1) || visit(candidate.originalError, depth + 1);
    };
    return visit(error, 0);
}
