"use client";

import { create } from "zustand";
import { persist } from "zustand/middleware";

import {
    AUTH_REFRESH_KEY,
    AUTH_TOKEN_KEY,
    fetchCurrentUser,
    login,
    logout,
    register,
    smsLogin,
    type PasswordLoginPayload,
    type RegisterPayload,
    type SmsLoginPayload,
    type AuthUser,
} from "@/services/api/auth";

type UserStore = {
    token: string;
    refreshToken: string;
    user: AuthUser | null;
    isReady: boolean;
    isLoading: boolean;
    setSession: (token: string, refreshToken: string, user: AuthUser) => void;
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

export const useUserStore = create<UserStore>()(
    persist(
        (set, get) => ({
            token: "",
            refreshToken: "",
            user: null,
            isReady: false,
            isLoading: false,
            setSession: (token, refreshToken, user) => {
                saveTokens(token, refreshToken);
                set({ token, refreshToken, user, isReady: true });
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
                localStorage.removeItem(AUTH_TOKEN_KEY);
                localStorage.removeItem(AUTH_REFRESH_KEY);
                set({ token: "", refreshToken: "", user: null, isReady: true });
            },
            hydrateUser: async () => {
                const token = get().token;
                if (!token) {
                    set({ user: null, isReady: true });
                    return;
                }
                set({ isLoading: true });
                try {
                    const user = await fetchCurrentUser(token);
                    if (user.role === "guest") {
                        get().clearSession();
                        return;
                    }
                    set({ user, isReady: true, isLoading: false });
                } catch {
                    get().clearSession();
                    set({ isLoading: false });
                }
            },
            login: async (payload) => {
                set({ isLoading: true });
                try {
                    const session = await login(payload);
                    saveTokens(session.token, session.refreshToken);
                    set({ token: session.token, refreshToken: session.refreshToken, user: session.user, isReady: true, isLoading: false });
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
                    saveTokens(session.token, session.refreshToken);
                    set({ token: session.token, refreshToken: session.refreshToken, user: session.user, isReady: true, isLoading: false });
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
                    saveTokens(session.token, session.refreshToken);
                    set({ token: session.token, refreshToken: session.refreshToken, user: session.user, isReady: true, isLoading: false });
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
                if (state) state.isReady = false;
            },
        },
    ),
);