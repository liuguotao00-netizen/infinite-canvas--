import { getDeviceId } from "@/shared/lib/device-id";

/**
 * 共享 API 客户端（唯一 fetch 封装）：
 * - 浏览器统一 `credentials: "include"` 走 HttpOnly Cookie 会话，不读写任何 token；
 * - 401 通过 single-flight `/api/auth/refresh` 刷新后重试一次，失败只通知本地会话失效；
 * - 超时 / AbortSignal 在整个响应体消费完成后才释放（流式/大文件取消失效修复）；
 * - 失败统一抛出 `ApiError`，业务 `reason` 只读取后端顶层字段（硬切，不兼容 data.reason/data.errorCode）。
 */

function createLinkedAbortSignal(signals: AbortSignal[]): { signal: AbortSignal; dispose: () => void } {
    const active = signals.filter(Boolean);
    if (!active.length) return { signal: new AbortController().signal, dispose: () => undefined };
    if (active.length === 1) return { signal: active[0]!, dispose: () => undefined };
    const candidate = AbortSignal as typeof AbortSignal & { any?: (inputs: AbortSignal[]) => AbortSignal };
    if (typeof candidate.any === "function") return { signal: candidate.any(active), dispose: () => undefined };
    const controller = new AbortController();
    const cleanups: Array<() => void> = [];
    const dispose = () => cleanups.splice(0).forEach((cleanup) => cleanup());
    const abortFrom = (signal: AbortSignal) => {
        dispose();
        controller.abort(signal.reason);
    };
    for (const signal of active) {
        if (signal.aborted) {
            abortFrom(signal);
            return { signal: controller.signal, dispose };
        }
        const listener = () => abortFrom(signal);
        signal.addEventListener("abort", listener, { once: true });
        cleanups.push(() => signal.removeEventListener("abort", listener));
    }
    return { signal: controller.signal, dispose };
}

export const apiBaseURL = "/api/v1";

export type ApiParams = Record<string, string | string[] | number | number[] | boolean | undefined>;

type ApiResponse<T> = {
    code: number;
    data: T;
    msg?: string;
    reason?: string;
    retryable?: boolean;
};

/** 带 HTTP 状态与业务 reason 的 API 错误（对齐后端顶层 reason 契约）。 */
export class ApiError extends Error {
    readonly status: number;
    readonly reason?: string;
    readonly data?: unknown;
    readonly retryable: boolean;

    constructor(message: string, status = 400, reason?: string, data?: unknown, retryable?: boolean) {
        super(message);
        this.name = "ApiError";
        this.status = status;
        this.reason = reason;
        this.data = data;
        this.retryable = retryable ?? (status === 0 || status === 408 || status === 429 || status >= 500);
    }
}

export function compactApiParams(params: ApiParams) {
    return Object.fromEntries(
        Object.entries(params).filter(([, value]) => value !== "" && value !== undefined && (!Array.isArray(value) || value.length > 0)),
    ) as ApiParams;
}

export function serializeApiParams(params?: ApiParams) {
    const queryParams = new URLSearchParams();
    for (const [key, value] of Object.entries(params || {})) {
        if (value === undefined) continue;
        if (Array.isArray(value)) value.forEach((item) => queryParams.append(key, String(item)));
        else queryParams.set(key, String(value));
    }
    return queryParams;
}

export type RawRequestOptions = RequestInit & {
    timeoutMs?: number;
};

type SessionHandlers = {
    onRefreshed?: (user: unknown) => void | Promise<void>;
    onExpired?: () => void;
    onCreditInsufficient?: () => void;
    onStorageLimit?: (reason: string) => void;
};

const sessionHandlers: SessionHandlers = {};

/** 由 auth-session 注册会话刷新/失效后的本地状态同步回调。 */
export function registerSessionHandlers(handlers: SessionHandlers) {
    Object.assign(sessionHandlers, handlers);
}

/** 注册算力不足时的 UI 引导（如弹窗跳转充值）。 */
export function registerCreditInsufficientHandler(handler: (() => void) | null) {
    sessionHandlers.onCreditInsufficient = handler ?? undefined;
}

/** 注册存储容量不足或只读时的 UI 引导。 */
export function registerStorageLimitHandler(handler: ((reason: string) => void) | null) {
    sessionHandlers.onStorageLimit = handler ?? undefined;
}

/** 真正不可刷新的凭据端点：登录/注册/短信/密码重置/refresh/token/logout。
 *  `/auth/me`、`/sessions`、`password/setup`、`phone/bind`、`account/delete` 允许 401 后 single-flight 刷新。 */
const NON_REFRESHABLE_AUTH_PATHS = [
    "/api/auth/login",
    "/api/auth/register",
    "/api/auth/sms/login",
    "/api/auth/sms/send",
    "/api/auth/sms/send-bound",
    "/api/auth/sms/verify",
    "/api/auth/password/reset",
    "/api/auth/refresh",
    "/api/auth/logout",
    "/api/auth/token",
];

export function isAuthEndpoint(url: string) {
    const path = url.split("?")[0] || "";
    return NON_REFRESHABLE_AUTH_PATHS.some((prefix) => path === prefix || path.startsWith(`${prefix}/`));
}

/** 规范取消错误：对外统一为 AbortError/“请求已取消”，避免暴露浏览器原始 signal reason 文案。 */
export function createAbortError(): DOMException {
    return new DOMException("请求已取消", "AbortError");
}

/** 识别 AbortSignal 取消：覆盖 DOMException、Error、CancelledError、包装 cause/originalError 与字符串形态。 */
export function isAbortError(error: unknown): boolean {
    const visit = (value: unknown, depth: number): boolean => {
        if (value == null || depth > 3) return false;
        if (typeof value === "string") {
            const text = value.toLowerCase();
            return text.includes("signal is aborted") || text.includes("the operation was aborted") || text.includes("请求已取消") || text.includes("aborterror");
        }
        if (typeof value !== "object") return false;
        const candidate = value as { name?: unknown; code?: unknown; message?: unknown; cause?: unknown; originalError?: unknown };
        if (candidate.name === "TimeoutError") return false;
        if (candidate.name === "AbortError" || candidate.name === "CancelledError") return true;
        if (candidate.code === 20 || candidate.code === "ABORT_ERR" || candidate.code === "ERR_CANCELED") return true;
        if (typeof candidate.message === "string") {
            const text = candidate.message.toLowerCase();
            if (text.includes("signal is aborted") || text.includes("the operation was aborted") || text.includes("请求已取消") || text.includes("aborterror")) return true;
        }
        return visit(candidate.cause, depth + 1) || visit(candidate.originalError, depth + 1);
    };
    return visit(error, 0);
}

/** Query/页面展示错误文案的唯一入口：取消错误返回空串，调用方不得弹 toast。 */
export function queryErrorMessage(error: unknown, fallback: string): string {
    if (!error || isAbortError(error)) return "";
    return error instanceof Error && error.message ? error.message : fallback;
}

function withBodyCleanup(response: Response, cleanup: () => void): Response {
    if (!response.body) {
        cleanup();
        return response;
    }
    const reader = response.body.getReader();
    const stream = new ReadableStream<Uint8Array>({
        async pull(controller) {
            try {
                const { done, value } = await reader.read();
                if (done) {
                    cleanup();
                    controller.close();
                    return;
                }
                controller.enqueue(value);
            } catch (error) {
                cleanup();
                controller.error(isAbortError(error) ? createAbortError() : error);
            }
        },
        async cancel(reason) {
            try {
                await reader.cancel(reason);
            } finally {
                cleanup();
            }
        },
    });
    const wrapped = new Response(stream, { status: response.status, statusText: response.statusText, headers: response.headers });
    Object.defineProperty(wrapped, "url", { value: response.url });
    Object.defineProperty(wrapped, "redirected", { value: response.redirected });
    return wrapped;
}

/** 明确鉴权失败（401/403）才判定会话失效；网络错误与 5xx 属于瞬时故障。 */
export function isDefinitiveAuthFailure(error: unknown) {
    return error instanceof ApiError && (error.status === 401 || error.status === 403);
}

let refreshPromise: Promise<void> | null = null;

/** 401 single-flight：仅用 HttpOnly refresh Cookie 轮换会话，不读写任何 token。 */
export function refreshCookieSession(): Promise<void> {
    if (!refreshPromise) {
        refreshPromise = (async () => {
            const deviceId = getDeviceId();
            let response: Response;
            try {
                response = await fetch("/api/auth/refresh", {
                    method: "POST",
                    credentials: "include",
                    headers: { "Content-Type": "application/json" },
                    body: JSON.stringify(deviceId ? { deviceId } : {}),
                });
            } catch (error) {
                if (isAbortError(error)) throw createAbortError();
                throw new ApiError("刷新登录状态失败，请检查网络", 0, undefined, undefined, true);
            }
            let payload: ApiResponse<unknown> | null = null;
            try {
                payload = (await response.json()) as ApiResponse<unknown>;
            } catch (error) {
                if (isAbortError(error)) throw createAbortError();
                payload = null;
            }
            if (response.status < 200 || response.status >= 300 || !payload || payload.code !== 0 || !payload.data) {
                throw new ApiError(payload?.msg || "登录状态已失效，请重新登录", response.status || 401, payload?.reason, undefined, payload?.retryable);
            }
            await sessionHandlers.onRefreshed?.(payload.data);
        })().finally(() => {
            refreshPromise = null;
        });
    }
    return refreshPromise;
}

/** 请求层裸响应入口：统一 fetch + Cookie 认证 + credentials include。 */
export async function requestResponse(url: string, options: RawRequestOptions = {}): Promise<Response> {
    const { timeoutMs, signal, headers, ...rest } = options;
    const mergedHeaders = new Headers(headers);
    const sameOriginApi = url.startsWith("/api/");
    const explicitAuthorization = mergedHeaders.has("Authorization");
    const signals: AbortSignal[] = [];
    if (signal) signals.push(signal);
    if (timeoutMs) signals.push(AbortSignal.timeout(timeoutMs));
    const linked = createLinkedAbortSignal(signals);
    if (linked.signal.aborted) {
        linked.dispose();
        throw createAbortError();
    }
    const send = () =>
        fetch(url, {
            ...rest,
            headers: mergedHeaders,
            credentials: sameOriginApi ? "include" : rest.credentials,
            ...(linked.signal ? { signal: linked.signal } : {}),
        });
    try {
        let response = await send();
        if (response.status === 401 && !isAuthEndpoint(url) && sameOriginApi && !explicitAuthorization) {
            try {
                await refreshCookieSession();
                await response.body?.cancel();
                response = await send();
            } catch (error) {
                // 仅服务端明确返回 401/403 时注销本地会话；瞬时网络错误/5xx 保留会话等待重试。
                if (isDefinitiveAuthFailure(error)) sessionHandlers.onExpired?.();
                // 刷新失败原样抛出，不把旧 401 响应返回给调用方。
                throw error;
            }
        }
        return withBodyCleanup(response, linked.dispose);
    } catch (error) {
        linked.dispose();
        if (linked.signal.aborted) {
            if ((linked.signal.reason as { name?: string } | undefined)?.name === "TimeoutError") throw linked.signal.reason;
            throw createAbortError();
        }
        if (signal?.aborted || isAbortError(error)) throw createAbortError();
        throw error;
    }
}

/** 将 Response 解析为统一 ApiError（仅读取顶层 reason/msg/data）。 */
export async function responseError(response: Response): Promise<ApiError> {
    let message = `请求失败：${response.status}`;
    let reason: string | undefined;
    let data: unknown;
    let retryable: boolean | undefined;
    try {
        const text = await response.text();
        if (text) {
            const payload = JSON.parse(text) as Partial<ApiResponse<unknown>>;
            if (typeof payload.msg === "string" && payload.msg) message = payload.msg;
            reason = payload.reason;
            data = payload.data;
            retryable = payload.retryable;
        }
    } catch (error) {
        if (isAbortError(error)) throw createAbortError();
        // 非 JSON 错误体保留状态码消息。
    }
    return new ApiError(message, response.status || 400, reason, data, retryable);
}

/** 读取二进制响应；非 2xx 统一抛出带状态码与后端消息的错误。 */
export async function requestBlob(url: string, options: RawRequestOptions = {}): Promise<Blob> {
    const response = await requestResponse(url, options);
    if (!response.ok) throw await responseError(response);
    try {
        return await response.blob();
    } catch (error) {
        if (options.signal?.aborted || isAbortError(error)) throw createAbortError();
        throw error;
    }
}

const STORAGE_LIMIT_REASONS = new Set(["storage_capacity_exceeded", "storage_read_only"]);

type ApiRequestConfig = {
    url: string;
    method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
    params?: ApiParams;
    data?: unknown;
    headers?: Record<string, string>;
    signal?: AbortSignal;
    allowNotModified?: boolean;
};

/** 解析统一响应信封：非 2xx 或 code !== 0 抛出 ApiError（reason 取顶层）。 */
export async function parseApiEnvelope<T>(response: Response): Promise<T> {
    let payload: ApiResponse<T> | null = null;
    try {
        const text = await response.text();
        if (text) payload = JSON.parse(text) as ApiResponse<T>;
    } catch (error) {
        if (isAbortError(error)) throw createAbortError();
        payload = null;
    }
    if (response.status < 200 || response.status >= 300 || !payload || payload.code !== 0) {
        const msg = payload?.msg || (response.status === 404 ? "接口不存在，请确认后端服务已启动" : `请求失败：${response.status}`);
        const reason = payload?.reason;
        if (reason === "insufficient_pool_credits") sessionHandlers.onCreditInsufficient?.();
        if (reason && STORAGE_LIMIT_REASONS.has(reason)) sessionHandlers.onStorageLimit?.(reason);
        throw new ApiError(msg, response.status || 400, reason, payload?.data, payload?.retryable);
    }
    return payload.data;
}

async function apiRequest<T>(config: ApiRequestConfig): Promise<T> {
    const query = serializeApiParams(config.params).toString();
    const target = query ? `${config.url}${config.url.includes("?") ? "&" : "?"}${query}` : config.url;
    const headers = new Headers(config.headers || {});
    let body: BodyInit | undefined;
    if (config.method !== "GET") {
        if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
        body = JSON.stringify(config.data ?? {});
    }
    let response: Response;
    try {
        response = await requestResponse(target, { method: config.method, headers, signal: config.signal, body });
    } catch (error) {
        if (config.signal?.aborted || isAbortError(error)) throw createAbortError();
        if ((error as { name?: unknown } | null)?.name === "TimeoutError") throw new ApiError("请求超时，请稍后重试", 408);
        if (error instanceof ApiError) throw error;
        throw new ApiError("接口连接失败，请确认后端服务已启动", 0);
    }
    if (response.status === 304 && config.allowNotModified) return { notModified: true } as T;
    try {
        return await parseApiEnvelope<T>(response);
    } catch (error) {
        if (config.signal?.aborted || isAbortError(error)) throw createAbortError();
        throw error;
    }
}

/** 发起 GET 并按统一信封返回 data。 */
export async function apiGet<T>(url: string, params?: ApiParams, signal?: AbortSignal): Promise<T> {
    return apiRequest<T>({ url, method: "GET", params, signal });
}

/** 发起 POST 并按统一信封返回 data。 */
export async function apiPost<T>(url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    return apiRequest<T>({ url, method: "POST", data: body ?? {}, signal });
}

/** 发起 PUT 并按统一信封返回 data。 */
export async function apiPut<T>(url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    return apiRequest<T>({ url, method: "PUT", data: body ?? {}, signal });
}

/** 发起 PATCH 并按统一信封返回 data。 */
export async function apiPatch<T>(url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    return apiRequest<T>({ url, method: "PATCH", data: body ?? {}, signal });
}

/** 发起 DELETE 并按统一信封返回 data。 */
export async function apiDelete<T>(url: string, signal?: AbortSignal): Promise<T> {
    return apiRequest<T>({ url, method: "DELETE", signal });
}

/** 读取原始 JSON 响应（非信封接口/静态 JSON），失败仍抛 ApiError。 */
export async function requestJSON<T>(url: string, options: RawRequestOptions & { params?: ApiParams } = {}): Promise<T> {
    const { params, ...rest } = options;
    let target = url;
    if (params) {
        const query = serializeApiParams(params).toString();
        target = query ? `${url}${url.includes("?") ? "&" : "?"}${query}` : url;
    }
    const response = await requestResponse(target, rest);
    if (!response.ok) throw await responseError(response);
    try {
        const text = await response.text();
        if (!text) return undefined as T;
        return JSON.parse(text) as T;
    } catch (error) {
        if (rest.signal?.aborted || isAbortError(error)) throw createAbortError();
        throw error;
    }
}

/** 读取 SSE/NDJSON 流；调用方消费完成后由流关闭触发底层 signal 释放。 */
export function requestStream(url: string, options: RawRequestOptions = {}) {
    return requestResponse(url, {
        ...options,
        headers: { Accept: "text/event-stream", ...(options.headers || {}) },
    });
}

/** 带登录态读取二进制资源（Cookie 自动携带，返回 Blob）。 */
export async function apiGetBlob(url: string, signal?: AbortSignal): Promise<Blob> {
    return requestBlob(url, { signal });
}

/** 下载 CSV 等二进制响应（带登录态，返回 Blob）。 */
export async function apiDownloadBlob(url: string, params?: ApiParams, signal?: AbortSignal): Promise<Blob> {
    const query = serializeApiParams(params).toString();
    const target = query ? `${url}${url.includes("?") ? "&" : "?"}${query}` : url;
    return requestBlob(target, { signal });
}

type UploadProgressOptions = { onProgress?: (progress: number) => void; signal?: AbortSignal; method?: string; headers?: Record<string, string>; contentType?: string };

function responseFromXhr(xhr: XMLHttpRequest): Response {
    const headers = new Headers();
    for (const line of xhr.getAllResponseHeaders().split(/\r?\n/)) {
        const separator = line.indexOf(":");
        if (separator <= 0) continue;
        headers.append(line.slice(0, separator).trim(), line.slice(separator + 1).trim());
    }
    const body = xhr.status === 204 || xhr.status === 304 ? null : (xhr.response as Blob | null);
    return new Response(body, { status: xhr.status, statusText: xhr.statusText, headers });
}

function sendUploadWithXhr(url: string, body: FormData | Blob | null, options: UploadProgressOptions): Promise<Response> {
    return new Promise((resolve, reject) => {
        const xhr = new XMLHttpRequest();
        const method = options.method || "POST";
        const abort = () => xhr.abort();
        const cleanup = () => {
            options.signal?.removeEventListener("abort", abort);
            xhr.upload.onprogress = null;
            xhr.onload = null;
            xhr.onerror = null;
            xhr.onabort = null;
            xhr.ontimeout = null;
        };
        xhr.open(method, url, true);
        for (const [key, value] of Object.entries(options.headers || {})) xhr.setRequestHeader(key, value);
        if (body instanceof Blob && options.contentType) xhr.setRequestHeader("Content-Type", options.contentType);
        xhr.withCredentials = url.startsWith("/api/");
        xhr.responseType = "blob";
        xhr.upload.onprogress = (event) => {
            if (!event.lengthComputable || event.total <= 0) return;
            options.onProgress?.(Math.min(1, event.loaded / event.total));
        };
        xhr.onload = () => {
            cleanup();
            resolve(responseFromXhr(xhr));
        };
        xhr.onerror = () => {
            cleanup();
            reject(new Error("上传连接失败，请检查网络"));
        };
        xhr.ontimeout = () => {
            cleanup();
            reject(new Error("上传超时"));
        };
        xhr.onabort = () => {
            cleanup();
            reject(createAbortError());
        };
        if (options.signal?.aborted) {
            reject(createAbortError());
            return;
        }
        options.signal?.addEventListener("abort", abort, { once: true });
        options.onProgress?.(0);
        xhr.send(body ?? undefined);
    });
}

/**
 * 带真实上传进度的 multipart 上传（普通/分片上传的统一底层）：
 * - 浏览器用 XHR upload.progress 上报 0..1，保持 Cookie 会话；
 * - 401 走 single-flight 刷新后重试一次；
 * - 网络错误按 p-retry 退避重试，AbortSignal/调用方取消不重试；
 * - 返回原始 Response，由调用方按统一 ApiError 信封解析。
 */
export async function uploadWithProgress(url: string, body: FormData | Blob | null, options: UploadProgressOptions = {}): Promise<Response> {
    const sameOriginApi = url.startsWith("/api/");
    const requestOnce = async (): Promise<Response> => {
        let response = await sendUploadWithXhr(url, body, options);
        if (response.status === 401 && !isAuthEndpoint(url) && sameOriginApi) {
            try {
                await refreshCookieSession();
                await response.body?.cancel();
                response = await sendUploadWithXhr(url, body, options);
            } catch (error) {
                if (isDefinitiveAuthFailure(error)) sessionHandlers.onExpired?.();
                throw error;
            }
        }
        return response;
    };
    const { default: pRetry, AbortError } = await import("p-retry");
    return pRetry(
        async () => {
            const response = await requestOnce();
            // 5xx 允许有限重试；4xx 属于确定性业务错误，直接交还调用方。
            if (response.status >= 500) {
                await response.body?.cancel().catch(() => undefined);
                throw new Error(`上传失败：${response.status}`);
            }
            return response;
        },
        {
            retries: 2,
            minTimeout: 300,
            maxTimeout: 2_000,
            factor: 2,
            signal: options.signal,
            onFailedAttempt: ({ error }) => {
                if (options.signal?.aborted) throw new AbortError(error);
                if (isAbortError(error)) throw new AbortError(error);
                if (error instanceof ApiError && error.status >= 400 && error.status < 500) throw new AbortError(error);
            },
        },
    ).catch((error: unknown) => {
        if (options.signal?.aborted || (error instanceof DOMException && error.name === "AbortError") || isAbortError(error)) {
            throw createAbortError();
        }
        if (error instanceof ApiError) throw error;
        throw new ApiError("上传连接失败，请检查网络", 0);
    });
}

/** 上传 FormData 并解析统一信封返回 data。 */
export async function uploadFormData<T>(url: string, formData: FormData, options: UploadProgressOptions = {}): Promise<T> {
    const response = await uploadWithProgress(url, formData, options);
    if (!response.ok) throw await responseError(response);
    return parseApiEnvelope<T>(response);
}

/** 从统一上传响应解析已成功结果（供分片上传等调用方复用）。 */
export async function parseUploadResponse<T>(response: Response, fallbackMessage = "上传失败"): Promise<T> {
    if (!response.ok) {
        const error = await responseError(response);
        throw new ApiError(error.message || fallbackMessage, error.status, error.reason, error.data, error.retryable);
    }
    return parseApiEnvelope<T>(response);
}
