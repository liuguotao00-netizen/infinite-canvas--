import axios from "axios";

import { isAuthEndpoint, invalidateLocalSession, whenAuthReady } from "@/lib/auth-session";
import { AUTH_REFRESH_KEY, AUTH_TOKEN_KEY, refreshSession } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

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
        method: "PATCH" as "PUT",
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
            const refreshToken = localStorage.getItem(AUTH_REFRESH_KEY) || useUserStore.getState().refreshToken || "";
            if (!refreshToken) throw new Error("登录状态已失效");
            const session = await refreshSession(refreshToken);
            localStorage.setItem(AUTH_TOKEN_KEY, session.token);
            localStorage.setItem(AUTH_REFRESH_KEY, session.refreshToken);
            useUserStore.getState().setSession(session.token, session.refreshToken, session.user);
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
    const token = useUserStore.getState().token || localStorage.getItem(AUTH_TOKEN_KEY) || "";
    if (!token) return config;
    return {
        ...config,
        headers: {
            ...headers,
            Authorization: `Bearer ${token}`,
        },
    };
}

async function apiRequest<T>(config: { url: string; method: "GET" | "POST" | "PUT" | "DELETE"; params?: ApiParams; data?: unknown; headers?: Record<string, string>; signal?: AbortSignal }, retried = false): Promise<T> {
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
            validateStatus: () => true,
        });
    } catch (err) {
        if (config.signal?.aborted || axios.isCancel(err) || (axios.isAxiosError(err) && err.code === "ERR_CANCELED")) {
            throw err;
        }
        throw new Error("接口连接失败，请确认后端服务已启动");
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
    }
    if (response.status < 200 || response.status >= 300 || payload.code !== 0) {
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
