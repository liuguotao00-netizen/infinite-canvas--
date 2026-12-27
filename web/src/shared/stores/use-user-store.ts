import { create } from "zustand";

import { login, logout, register, smsLogin, type PasswordLoginPayload, type RegisterPayload, type SmsLoginPayload, type AuthUser } from "@/shared/api/auth";
import { setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import { authUserProfileEqual, mergeAuthUser, sameAuthUserIdentity } from "@/shared/lib/auth-user-merge";

export type AuthStatus = "unknown" | "refreshing" | "authenticated" | "guest" | "offlineError";

type UserStore = {
    user: AuthUser | null;
    status: AuthStatus;
    isReady: boolean;
    isLoading: boolean;
    setSession: (user: AuthUser) => void;
    /** /auth/me 等轻量刷新：仅合并资料字段，不触发账号会话重绑与画布重载。 */
    refreshUserSession: (user: AuthUser) => void;
    clearLocalSession: (reason?: AccountSessionClearReason) => void;
    clearSession: () => Promise<void>;
    login: (payload: PasswordLoginPayload) => Promise<AuthUser>;
    smsLogin: (payload: SmsLoginPayload) => Promise<AuthUser>;
    register: (payload: RegisterPayload) => Promise<AuthUser>;
};

export type AccountSessionAction = "establish" | "clear";
export type AccountSessionClearReason = "logout" | "expired" | "offline";
type AccountSessionHandler = (action: AccountSessionAction, userId?: string, reason?: AccountSessionClearReason) => void;

let accountSessionHandler: AccountSessionHandler | null = null;

/** 由 app 在构造运行时后绑定账号会话协作，避免 store 之间循环静态依赖。 */
export function bindAccountSessionCoordinator(handler: AccountSessionHandler) {
    accountSessionHandler = handler;
}

function runAccountSessionSideEffects(action: AccountSessionAction, userId?: string, reason?: AccountSessionClearReason) {
    if (!accountSessionHandler) {
        throw new Error("账号会话协作尚未绑定，请确认应用入口已构造运行时");
    }
    accountSessionHandler(action, userId, reason);
}

export const useUserStore = create<UserStore>()((set, get) => ({
    user: null,
    status: "unknown",
    isReady: false,
    isLoading: false,
    setSession: (user) => {
        setAuthUserSnapshot(user);
        set({ user, status: "authenticated", isReady: true, isLoading: false });
        if (user?.id) runAccountSessionSideEffects("establish", user.id);
    },
    refreshUserSession: (user) => {
        const current = get().user;
        if (!sameAuthUserIdentity(current, user)) {
            get().setSession(user);
            return;
        }
        const merged = mergeAuthUser(current!, user);
        setAuthUserSnapshot(merged);
        if (authUserProfileEqual(current!, merged)) return;
        set({ user: merged, status: "authenticated", isReady: true, isLoading: false });
    },
    clearLocalSession: (reason = "logout") => {
        setAuthUserSnapshot(null);
        set({ user: null, status: "guest", isReady: true, isLoading: false });
        runAccountSessionSideEffects("clear", undefined, reason);
    },
    clearSession: async () => {
        try {
            await logout();
        } finally {
            // 无论服务端登出接口成功与否，都必须在 finally 中无条件清空本地会话，避免网络异常将用户锁死在伪登录态。
            get().clearLocalSession("logout");
        }
    },
    login: async (payload) => {
        set({ isLoading: true });
        try {
            const user = await login(payload);
            get().setSession(user);
            return user;
        } catch (error) {
            set({ isLoading: false });
            throw error;
        }
    },
    smsLogin: async (payload) => {
        set({ isLoading: true });
        try {
            const user = await smsLogin(payload);
            get().setSession(user);
            return user;
        } catch (error) {
            set({ isLoading: false });
            throw error;
        }
    },
    register: async (payload) => {
        set({ isLoading: true });
        try {
            const user = await register(payload);
            get().setSession(user);
            return user;
        } catch (error) {
            set({ isLoading: false });
            throw error;
        }
    },
}));
