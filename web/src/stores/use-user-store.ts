"use client";

import { create } from "zustand";
import { persist } from "zustand/middleware";

import {
    AUTH_REFRESH_KEY,
    AUTH_TOKEN_KEY,
    login,
    logout,
    register,
    smsLogin,
    type PasswordLoginPayload,
    type RegisterPayload,
    type SmsLoginPayload,
    type AuthUser,
} from "@/services/api/auth";

export type AuthStatus = "booting" | "anonymous" | "authenticated";

type UserStore = {
    token: string;
    refreshToken: string;
    user: AuthUser | null;
    status: AuthStatus;
    isReady: boolean;
    isLoading: boolean;
    setSession: (token: string, refreshToken: string, user: AuthUser) => void;
    clearLocalSession: () => void;
    clearSession: () => Promise<void>;
    hydrateUser: () => Promise<void>;
    login: (payload: PasswordLoginPayload) => Promise<AuthUser>;
    smsLogin: (payload: SmsLoginPayload) => Promise<AuthUser>;
    register: (payload: RegisterPayload) => Promise<AuthUser>;
};

function saveTokens(token: string, refreshToken: string) {
    localStorage.setItem(AUTH_TOKEN_KEY, token);
    localStorage.setItem(AUTH_REFRESH_KEY, refreshToken);
}

function clearTokens() {
    localStorage.removeItem(AUTH_TOKEN_KEY);
    localStorage.removeItem(AUTH_REFRESH_KEY);
}

function runAccountSessionSideEffects(action: "establish", token: string, userId: string): void;
function runAccountSessionSideEffects(action: "clear"): void;
function runAccountSessionSideEffects(action: "establish" | "clear", token?: string, userId?: string) {
    void import("@/lib/account-session").then(({ establishAccountSession, clearAccountSession }) => {
        if (action === "clear") clearAccountSession();
        else if (token && userId) establishAccountSession(token, userId);
    });
}

export const useUserStore = create<UserStore>()(
    persist(
        (set, get) => ({
            token: "",
            refreshToken: "",
            user: null,
            status: "booting",
            isReady: false,
            isLoading: false,
            setSession: (token, refreshToken, user) => {
                saveTokens(token, refreshToken);
                set({ token, refreshToken, user, status: "authenticated", isReady: true, isLoading: false });
                if (user?.id) runAccountSessionSideEffects("establish", token, user.id);
            },
            clearLocalSession: () => {
                clearTokens();
                set({ token: "", refreshToken: "", user: null, status: "anonymous", isReady: true, isLoading: false });
                runAccountSessionSideEffects("clear");
            },
            clearSession: async () => {
                const token = get().token;
                if (token) {
                    try {
                        await logout(token);
                    } catch {
                        /* 本地仍清除会话 */
                    }
                }
                get().clearLocalSession();
            },
            hydrateUser: async () => {
                const { bootstrapAuthSession } = await import("@/lib/auth-session");
                await bootstrapAuthSession();
            },
            login: async (payload) => {
                set({ isLoading: true });
                try {
                    const session = await login(payload);
                    get().setSession(session.token, session.refreshToken, session.user);
                    return session.user;
                } catch (error) {
                    set({ isLoading: false });
                    throw error;
                }
            },
            smsLogin: async (payload) => {
                set({ isLoading: true });
                try {
                    const session = await smsLogin(payload);
                    get().setSession(session.token, session.refreshToken, session.user);
                    return session.user;
                } catch (error) {
                    set({ isLoading: false });
                    throw error;
                }
            },
            register: async (payload) => {
                set({ isLoading: true });
                try {
                    const session = await register(payload);
                    get().setSession(session.token, session.refreshToken, session.user);
                    return session.user;
                } catch (error) {
                    set({ isLoading: false });
                    throw error;
                }
            },
        }),
        {
            name: "mfncanvas-user-store-v2",
            partialize: (state) => ({ token: state.token, refreshToken: state.refreshToken }),
            onRehydrateStorage: () => (state) => {
                if (state) {
                    state.status = "booting";
                    state.isReady = false;
                }
            },
        },
    ),
);
