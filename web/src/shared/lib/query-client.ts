import { QueryClient } from "@tanstack/react-query";

import { ApiError, isAbortError } from "@/shared/api/client";

/**
 * 全局 Query 重试策略：
 * - 被取消（AbortError）或确定的客户端业务错误（ApiError 4xx）绝不重试；
 * - 网络抖动（status === 0）或服务端 5xx 最多自动重试 1 次。
 */
export function shouldRetryQuery(failureCount: number, error: unknown): boolean {
    if (failureCount >= 1) return false;
    if (isAbortError(error)) return false;
    if (error instanceof ApiError) {
        if (error.status >= 400 && error.status < 500) return false;
        return error.status === 0 || error.status >= 500 || error.retryable;
    }
    return true;
}

export const appQueryClient = new QueryClient({
    defaultOptions: {
        queries: {
            staleTime: 30_000,
            gcTime: 5 * 60_000,
            retry: shouldRetryQuery,
            refetchOnWindowFocus: false,
        },
    },
});
