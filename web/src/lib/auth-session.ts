"use client";

import { AUTH_REFRESH_KEY, AUTH_TOKEN_KEY, fetchCurrentUser } from "@/services/api/auth";
import { useUserStore, type AuthStatus } from "@/stores/use-user-store";

export type { AuthStatus };

let bootstrapPromise: Promise<void> | null = null;
let bootstrapFinished = false;

function waitForPersistHydration() {
    if (useUserStore.persist.hasHydrated()) return Promise.resolve();
    return new Promise<void>((resolve) => {
        const unsub = useUserStore.persist.onFinishHydration(() => {
            unsub();
            resolve();
        });
        if (useUserStore.persist.hasHydrated()) {
            unsub();
            resolve();
        }
    });
}

/** 只清本地会话，不打 logout 接口，避免与 refresh/bootstrap 互相踩踏 */
export function invalidateLocalSession() {
    useUserStore.getState().clearLocalSession();
}

/**
 * 应用启动时唯一会话引导：等 persist → 校验 /me（可经 apiRequest 刷新）→ authenticated | anonymous。
 * 全程只跑一次；并发调用共享同一 Promise。
 */
export function bootstrapAuthSession() {
    if (bootstrapPromise) return bootstrapPromise;
    bootstrapPromise = (async () => {
        useUserStore.setState({ status: "booting", isReady: false, isLoading: true });
        try {
            await waitForPersistHydration();
            const token = useUserStore.getState().token || localStorage.getItem(AUTH_TOKEN_KEY) || "";
            const refreshToken = useUserStore.getState().refreshToken || localStorage.getItem(AUTH_REFRESH_KEY) || "";
            if (!token) {
                invalidateLocalSession();
                return;
            }
            if (token !== useUserStore.getState().token || refreshToken !== useUserStore.getState().refreshToken) {
                useUserStore.setState({ token, refreshToken });
            }
            try {
                const user = await fetchCurrentUser(token);
                if (user.role === "guest") {
                    invalidateLocalSession();
                    return;
                }
                const latest = useUserStore.getState();
                useUserStore.getState().setSession(latest.token || token, latest.refreshToken || refreshToken, user);
            } catch {
                invalidateLocalSession();
            }
        } finally {
            bootstrapFinished = true;
            const state = useUserStore.getState();
            if (!state.isReady || state.status === "booting") {
                useUserStore.setState({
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
export function whenAuthReady() {
    if (bootstrapFinished && useUserStore.getState().status !== "booting") return Promise.resolve();
    return bootstrapAuthSession();
}

export function isAuthEndpoint(url: string) {
    return url.startsWith("/api/auth/");
}
