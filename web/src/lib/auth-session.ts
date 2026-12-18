"use client";

import { clearAuthTokens, readAccessToken, readRefreshToken } from "@/lib/auth-token";
import { setAuthUserSnapshot } from "@/lib/auth-user";

export type AuthStatus = "booting" | "anonymous" | "authenticated";

let bootstrapPromise: Promise<void> | null = null;
let bootstrapFinished = false;

async function loadUserStore() {
    const { useUserStore } = await import("@/stores/use-user-store");
    return useUserStore;
}

async function waitForPersistHydration() {
    const store = await loadUserStore();
    if (store.persist.hasHydrated()) return;
    await new Promise<void>((resolve) => {
        const unsub = store.persist.onFinishHydration(() => {
            unsub();
            resolve();
        });
        if (store.persist.hasHydrated()) {
            unsub();
            resolve();
        }
    });
}

/** 只清本地会话，不打 logout 接口，避免与 refresh/bootstrap 互相踩踏 */
export function invalidateLocalSession() {
    clearAuthTokens();
    setAuthUserSnapshot(null);
    void loadUserStore().then((store) => store.getState().clearLocalSession());
    void import("@/services/api/request")
        .then(({ requestResponse }) => requestResponse("/api/auth/logout", { method: "POST", auth: false, credentials: "include", headers: { "Content-Type": "application/json" } }))
        .catch(() => undefined);
}

/**
 * 应用启动时唯一会话引导：等 persist → 校验 /me（可经 apiRequest 刷新）→ authenticated | anonymous。
 * 全程只跑一次；并发调用共享同一 Promise。
 */
export function bootstrapAuthSession() {
    if (bootstrapPromise) return bootstrapPromise;
    bootstrapPromise = (async () => {
        const store = await loadUserStore();
        store.setState({ status: "booting", isReady: false, isLoading: true });
        try {
            await waitForPersistHydration();
            const token = store.getState().token || readAccessToken();
            const refreshToken = store.getState().refreshToken || readRefreshToken();
            if (!token) {
                clearAuthTokens();
                invalidateLocalSession();
                return;
            }
            if (token !== store.getState().token || refreshToken !== store.getState().refreshToken) {
                store.setState({ token, refreshToken });
            }
            try {
                const { fetchCurrentUser } = await import("@/services/api/auth");
                const user = await fetchCurrentUser(token);
                if (user.role === "guest") {
                    invalidateLocalSession();
                    return;
                }
                const latest = store.getState();
                latest.setSession(latest.token || token, latest.refreshToken || refreshToken, user);
            } catch {
                invalidateLocalSession();
            }
        } finally {
            bootstrapFinished = true;
            const state = store.getState();
            if (!state.isReady || state.status === "booting") {
                store.setState({
                    isReady: true,
                    isLoading: false,
                    status: state.token && state.user ? "authenticated" : "anonymous",
                });
            }
        }
    })();
    return bootstrapPromise;
}

/** 任意需登录接口 / 远端 hydrate 前等待会话引导结束 */
export async function whenAuthReady() {
    if (bootstrapFinished) {
        const store = await loadUserStore();
        if (store.getState().status !== "booting") return;
    }
    await bootstrapAuthSession();
}

export function isAuthEndpoint(url: string) {
    return url.startsWith("/api/auth/");
}

/** 重新拉取当前用户信息（按需动态加载 store，避免 lib 静态依赖 stores）。 */
export async function refreshCurrentUser() {
    const token = readAccessToken();
    if (!token) return;
    const { fetchCurrentUser } = await import("@/services/api/auth");
    const user = await fetchCurrentUser(token);
    if (user.role === "guest") {
        invalidateLocalSession();
        return;
    }
    await applyRefreshedSession(token, readRefreshToken(), user);
}

/** 刷新 token 后同步 token、用户信息与权限快照。 */
export async function applyRefreshedSession(token: string, refreshToken: string, user: import("@/services/api/auth").AuthUser) {
    const store = await loadUserStore();
    store.getState().setSession(token, refreshToken, user);
}
