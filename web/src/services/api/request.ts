import axios from "axios";

import { applyRefreshedSession, isAuthEndpoint, invalidateLocalSession, whenAuthReady } from "@/lib/auth-session";
import { readAccessToken, readRefreshToken } from "@/lib/auth-token";
import { createLinkedAbortSignal } from "@/lib/abort-signal";
import { workspaceApiPath } from "@/lib/workspace-routes";

export const apiBaseURL = "/api/v1";

function rewriteApiUrl(url: string, method = "GET") {
    if (!url.startsWith("/api/v1")) return url;
    return workspaceApiPath(url, undefined, method);
}

export type ApiParams = Record<string, string | string[] | number | number[] | undefined>;

type ApiResponse<T> = {
    code: number;
    data: T;
    msg: string;
};

/** 带 HTTP 状态与业务 reason 的 API 错误（对齐影策冲突恢复）。 */
export class ApiError extends Error {
    readonly status: number;
    readonly reason?: string;
    readonly data?: unknown;

    constructor(message: string, status = 400, reason?: string, data?: unknown) {
        super(message);
        this.name = "ApiError";
        this.status = status;
        this.reason = reason;
        this.data = data;
    }
}

export function compactApiParams(params: ApiParams) {
    return Object.fromEntries(Object.entries(params).filter(([, value]) => value !== "" && value !== undefined && (!Array.isArray(value) || value.length > 0))) as ApiParams;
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
    /** 未显式传 Authorization 时，自动附加当前登录用户的 Bearer token。 */
    auth?: boolean;
    timeoutMs?: number;
};

/** 请求层裸响应入口：所有非 JSON 包装（媒体、SSE、上传、本地 Agent）统一从这里发起。 */
export async function requestResponse(url: string, options: RawRequestOptions = {}): Promise<Response> {
    const { auth, timeoutMs, signal, headers, ...rest } = options;
    url = rewriteApiUrl(url, rest.method || "GET");
    const mergedHeaders = new Headers(headers);
    const sameOriginApi = url.startsWith("/api/") && !isAuthEndpoint(url);
    const shouldAuth = auth === undefined ? sameOriginApi : auth;
    const attachToken = async () => {
        if (!shouldAuth || mergedHeaders.has("Authorization")) return;
        if (!isAuthEndpoint(url)) await whenAuthReady();
        const token = readAccessToken();
        if (token) mergedHeaders.set("Authorization", `Bearer ${token}`);
    };
    await attachToken();
    const signals: AbortSignal[] = [];
    if (signal) signals.push(signal);
    if (timeoutMs) signals.push(AbortSignal.timeout(timeoutMs));
    const linked = createLinkedAbortSignal(signals);
    const send = () =>
        fetch(url, {
            ...rest,
            headers: mergedHeaders,
            credentials: sameOriginApi ? "include" : rest.credentials,
            ...(linked.signal ? { signal: linked.signal } : {}),
        });
    try {
        let response = await send();
        if (response.status === 401 && !isAuthEndpoint(url) && (shouldAuth || mergedHeaders.has("Authorization"))) {
            try {
                const token = await refreshAccessToken();
                mergedHeaders.set("Authorization", `Bearer ${token}`);
                response = await send();
            } catch {
                invalidateLocalSession();
            }
        }
        return response;
    } finally {
        linked.dispose();
    }
}

async function responseError(response: Response): Promise<ApiError> {
    let message = `请求失败：${response.status}`;
    let reason: string | undefined;
    let data: unknown;
    try {
        const text = await response.text();
        if (text) {
            const payload = JSON.parse(text) as Partial<ApiResponse<unknown>>;
            if (typeof payload.msg === "string" && payload.msg) message = payload.msg;
            const detail = payload.data as { reason?: string; errorCode?: string } | null | undefined;
            reason = detail?.reason || detail?.errorCode;
            data = payload.data;
        }
    } catch {
        // 非 JSON 错误体保留状态码消息。
    }
    return new ApiError(message, response.status || 400, reason, data);
}

/** 读取二进制响应；非 2xx 统一抛出带状态码与后端消息的错误。 */
export async function requestBlob(url: string, options: RawRequestOptions = {}): Promise<Blob> {
    const response = await requestResponse(url, options);
    if (!response.ok) throw await responseError(response);
    return response.blob();
}

export async function apiGet<T>(url: string, params?: ApiParams, token?: string, signal?: AbortSignal): Promise<T> {
    return apiRequest<T>({
        url,
        method: "GET",
        params: params || undefined,
        headers: token ? { Authorization: `Bearer ${token}` } : undefined,
        signal,
    });
}

export async function apiPost<T>(url: string, body?: unknown, token?: string, signal?: AbortSignal): Promise<T> {
    return apiRequest<T>({
        url,
        method: "POST",
        data: body ?? {},
        headers: {
            "Content-Type": "application/json",
            ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
        signal,
    });
}

export async function apiPut<T>(url: string, body?: unknown, token?: string): Promise<T> {
    return apiRequest<T>({
        url,
        method: "PUT",
        data: body ?? {},
        headers: {
            "Content-Type": "application/json",
            ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
    });
}

export async function apiPatch<T>(url: string, body?: unknown, token?: string): Promise<T> {
    return apiRequest<T>({
        url,
        method: "PATCH",
        data: body ?? {},
        headers: {
            "Content-Type": "application/json",
            ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
    });
}

export async function apiDelete<T>(url: string, token?: string): Promise<T> {
    return apiRequest<T>({
        url,
        method: "DELETE",
        headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    });
}

/** 带登录态读取二进制资源（返回 Blob）。 */
export async function apiGetBlob(url: string, token?: string): Promise<Blob> {
    return requestBlob(url, { auth: !token, headers: token ? { Authorization: `Bearer ${token}` } : undefined });
}

/** 下载 CSV 等二进制响应（带登录态，返回 Blob）。 */
export async function apiDownloadBlob(url: string, params?: ApiParams, token?: string): Promise<Blob> {
    const query = serializeApiParams(params).toString();
    const target = query ? `${url}${url.includes("?") ? "&" : "?"}${query}` : url;
    return requestBlob(target, { auth: !token, headers: token ? { Authorization: `Bearer ${token}` } : undefined });
}

let refreshPromise: Promise<string> | null = null;

let onCreditInsufficient: (() => void) | null = null;
let onStorageLimit: ((reason: string) => void) | null = null;

const STORAGE_LIMIT_REASONS = new Set(["storage_capacity_exceeded", "storage_read_only"]);

/** 注册算力不足时的 UI 引导（如弹窗跳转充值）。 */
export function registerCreditInsufficientHandler(handler: (() => void) | null) {
    onCreditInsufficient = handler;
}

/** 注册存储容量不足或只读时的 UI 引导。 */
export function registerStorageLimitHandler(handler: ((reason: string) => void) | null) {
    onStorageLimit = handler;
}

async function refreshAccessToken(): Promise<string> {
    if (!refreshPromise) {
        refreshPromise = (async () => {
            const refreshToken = readRefreshToken();
            if (!refreshToken) throw new Error("登录状态已失效");
            const response = await axios.request<ApiResponse<{ token: string; refreshToken: string; expiresIn: number; user: import("@/services/api/auth").AuthUser }>>({
                url: "/api/auth/refresh",
                method: "POST",
                data: { refreshToken },
                withCredentials: true,
                validateStatus: () => true,
            });
            const payload = response.data;
            if (response.status < 200 || response.status >= 300 || !payload || payload.code !== 0 || !payload.data?.token) {
                throw new Error(payload?.msg || "登录状态已失效");
            }
            const session = payload.data;
            if (session.user) {
                await applyRefreshedSession(session.token, session.refreshToken, session.user);
            } else {
                const { saveAuthTokens } = await import("@/lib/auth-token");
                saveAuthTokens(session.token, session.refreshToken);
            }
            return session.token;
        })().finally(() => {
            refreshPromise = null;
        });
    }
    return refreshPromise;
}

type ApiMethod = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

function withLatestToken(config: { url: string; method: ApiMethod; params?: ApiParams; data?: unknown; headers?: Record<string, string>; signal?: AbortSignal }) {
    const headers = config.headers;
    if (!headers?.Authorization) return config;
    const token = readAccessToken();
    if (!token) {
        const { Authorization: _stale, ...rest } = headers;
        return { ...config, headers: rest };
    }
    return {
        ...config,
        headers: {
            ...headers,
            Authorization: `Bearer ${token}`,
        },
    };
}

async function apiRequest<T>(config: { url: string; method: ApiMethod; params?: ApiParams; data?: unknown; headers?: Record<string, string>; signal?: AbortSignal; extraHeaders?: Record<string, string>; allowNotModified?: boolean }, retried = false): Promise<T> {
    config = { ...config, url: rewriteApiUrl(config.url, config.method) };
    if (!isAuthEndpoint(config.url)) {
        await whenAuthReady();
        config = withLatestToken(config);
    }

    let response;
    try {
        response = await axios.request<ApiResponse<T>>({
            url: config.url,
            method: config.method,
            params: config.params,
            paramsSerializer: { serialize: (params) => serializeApiParams(params as ApiParams).toString() },
            data: config.data,
            headers: config.headers,
            signal: config.signal,
            withCredentials: config.url.startsWith("/api/"),
            validateStatus: () => true,
        });
    } catch (err) {
        if (config.signal?.aborted || axios.isCancel(err) || (axios.isAxiosError(err) && err.code === "ERR_CANCELED")) {
            throw err;
        }
        throw new Error("接口连接失败，请确认后端服务已启动");
    }

    if (response.status === 304 && config.allowNotModified) {
        return { notModified: true } as T;
    }

    const result = response.data;
    if (!result || typeof result !== "object") {
        throw new Error(response.status === 404 ? "接口不存在，请确认后端服务已启动" : "接口返回异常，请稍后重试");
    }

    const payload = result as ApiResponse<T>;
    if (response.status === 401 && !retried && config.url !== "/api/auth/refresh") {
        try {
            const token = await refreshAccessToken();
            return apiRequest<T>(
                {
                    ...config,
                    headers: {
                        ...config.headers,
                        Authorization: `Bearer ${token}`,
                    },
                },
                true,
            );
        } catch {
            invalidateLocalSession();
        }
    }    if (response.status < 200 || response.status >= 300 || payload.code !== 0) {
        const msg = payload.msg || "请求失败";
        if (msg === "算力点不足") {
            onCreditInsufficient?.();
        }
        const data = payload.data as { reason?: string; errorCode?: string } | null;
        const reason = data?.reason || data?.errorCode;
        if (reason && STORAGE_LIMIT_REASONS.has(reason)) {
            onStorageLimit?.(reason);
        }
        throw new ApiError(msg, response.status || 400, reason, payload.data);
    }

    return payload.data;
}
