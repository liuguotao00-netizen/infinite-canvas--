"use client";

import { isDefinitiveAuthFailure, refreshCookieSession, registerSessionHandlers } from "@/shared/api/client";
import { setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import { fetchCurrentUser, type AuthUser } from "@/shared/api/auth";
import { useUserStore } from "@/shared/stores/use-user-store";

/**
 * 会话状态机：unknown -> refreshing -> authenticated | guest | offlineError。
 * - `/api/auth/me` 返回 guest 或 401 时，single-flight 调用一次 `/api/auth/refresh`；
 * - refresh 明确 401/403 视为 guest 并清理本地会话；
 * - refresh 网络/5xx 失败保留 offlineError，不清本地缓存/登录态，等待联网重试。
 */
let bootstrapPromise: Promise<void> | null = null;
let bootstrapFinished = false;

/**
 * 只清本地会话，不打 logout/refresh 接口，避免与刷新/bootstrap 互相踩踏。
 * 同步调用用户 store 的 clearLocalSession，由账号会话模块负责后续作用域清理。
 */
export function invalidateLocalSession() {
    setAuthUserSnapshot(null);
    useUserStore.getState().clearLocalSession("expired");
}

registerSessionHandlers({
    onRefreshed: async (user) => {
        const candidate = user as { id?: string; role?: string } | null;
        if (!candidate || !candidate.id || candidate.role === "guest") return;
        await applyRefreshedSession(user as AuthUser);
    },
    onExpired: () => {
        invalidateLocalSession();
    },
});

/** 用单飞 refresh 尝试恢复会话：401/403 -> guest；网络/5xx -> offline。 */
async function restoreByRefresh(): Promise<"authenticated" | "guest" | "offline"> {
    try {
        await refreshCookieSession();
    } catch (error) {
        return isDefinitiveAuthFailure(error) ? "guest" : "offline";
    }
    const state = useUserStore.getState();
    return state.user && state.user.role !== "guest" ? "authenticated" : "guest";
}

function markOfflineError() {
    // 保留已有 user/snapshot 与本地 IndexedDB 缓存，仅标记离线错误等待重试。
    useUserStore.setState({ status: "offlineError", isReady: true, isLoading: false });
}

/**
 * 应用启动时唯一会话引导：状态机 unknown -> refreshing -> authenticated | guest | offlineError。
 * 全程只跑一次；并发调用共享同一 Promise。
 */
export function bootstrapAuthSession() {
    if (bootstrapPromise) return bootstrapPromise;
    bootstrapPromise = (async () => {
        useUserStore.setState({ status: "refreshing", isReady: false, isLoading: true });
        try {
            let user: AuthUser | null = null;
            try {
                user = await fetchCurrentUser();
            } catch (error) {
                if (!isDefinitiveAuthFailure(error)) {
                    markOfflineError();
                    return;
                }
                user = null;
            }
            if (!user || user.role === "guest") {
                const outcome = await restoreByRefresh();
                if (outcome === "offline") {
                    markOfflineError();
                    return;
                }
                if (outcome === "guest") {
                    invalidateLocalSession();
                    return;
                }
                return;
            }
            await applyRefreshedSession(user);
        } finally {
            bootstrapFinished = true;
            const state = useUserStore.getState();
            if (!state.isReady || state.status === "refreshing" || state.status === "unknown") {
                useUserStore.setState({
                    isReady: true,
                    isLoading: false,
                    status: state.user ? "authenticated" : "guest",
                });
            }
        }
    })();
    return bootstrapPromise;
}

/** 离线错误后联网重试启动会话；非 offlineError 状态直接复用已完成的引导。 */
export function retryBootstrapAuthSession() {
    if (useUserStore.getState().status === "offlineError") {
        bootstrapPromise = null;
        bootstrapFinished = false;
    }
    return bootstrapAuthSession();
}

/** 任意需登录接口 / 远端 hydrate 前等待会话引导结束（offlineError 也放行，使用本地缓存）。 */
export async function whenAuthReady() {
    const status = useUserStore.getState().status;
    if (bootstrapFinished && status !== "refreshing" && status !== "unknown") return;
    await bootstrapAuthSession();
}

/** 重新拉取当前用户信息并同步到用户 store。 */
export async function refreshCurrentUser() {
    let user: AuthUser;
    try {
        user = await fetchCurrentUser();
    } catch (error) {
        if (isDefinitiveAuthFailure(error)) {
            invalidateLocalSession();
            return;
        }
        throw error;
    }
    if (!user || user.role === "guest") {
        const outcome = await restoreByRefresh();
        if (outcome === "guest") {
            invalidateLocalSession();
            return;
        }
        if (outcome === "offline") {
            markOfflineError();
            return;
        }
        return;
    }
    await applyRefreshedSession(user);
}

/** 刷新后同步用户信息与权限快照；不再携带任何 token。 */
export async function applyRefreshedSession(user: AuthUser) {
    useUserStore.getState().refreshUserSession(user);
}
