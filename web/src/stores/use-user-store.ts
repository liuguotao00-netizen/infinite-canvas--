"use client";

import { create } from "zustand";
import { persist } from "zustand/middleware";

import { login, logout, register, smsLogin, type PasswordLoginPayload, type RegisterPayload, type SmsLoginPayload, type AuthUser } from "@/services/api/auth";
import { clearAuthTokens, onAuthTokensChanged, readAccessToken, readRefreshToken, saveAuthTokens } from "@/lib/auth-token";
import { setAuthUserSnapshot } from "@/lib/auth-user";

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
    saveAuthTokens(token, refreshToken);
}

function clearTokens() {
    clearAuthTokens();
}

function runAccountSessionSideEffects(action: "establish", token: string, userId: string): void;
function runAccountSessionSideEffects(action: "clear"): void;
function runAccountSessionSideEffects(action: "establish" | "clear", token?: string, userId?: string) {
    void import("@/lib/account-session").then(({ applyAccountSession }) => {
        if (action === "clear") void applyAccountSession(null);
        else if (token && userId) void applyAccountSession({ token, userId });
    });
}

export const useUserStore = create<UserStore>()(
    persist(
        (set, get) => ({
            token: readAccessToken(),
            refreshToken: readRefreshToken(),
            user: null,
            status: "booting",
            isReady: false,
            isLoading: false,
            setSession: (token, refreshToken, user) => {
                saveTokens(token, refreshToken);
                setAuthUserSnapshot(user);
                set({ token, refreshToken, user, status: "authenticated", isReady: true, isLoading: false });
                if (user?.id) runAccountSessionSideEffects("establish", token, user.id);
            },
            clearLocalSession: () => {
                clearTokens();
                setAuthUserSnapshot(null);
                set({
                    token: "",
                    refreshToken: "",
                    user: null,
                    status: "anonymous",
                    isReady: true,
                    isLoading: false,
                });
                runAccountSessionSideEffects("clear");
            },
            clearSession: async () => {
                const token = get().token;
                if (token) await logout(token).catch(() => undefined);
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
            partialize: () => ({}),
            merge: (_persisted, current) => current,
            onRehydrateStorage: () => (state) => {
                if (state) {
                    state.status = "booting";
                    state.isReady = false;
                }
            },
        },
    ),
);

onAuthTokensChanged((token, refreshToken) => {
    const state = useUserStore.getState();
    if (state.token === token && state.refreshToken === refreshToken) return;
    if (!token) {
        useUserStore.setState({ token: "", refreshToken: "" });
        return;
    }
    useUserStore.setState({
        token,
        refreshToken,
        ...(state.user ? { status: "authenticated" as const, isReady: true, isLoading: false } : {}),
    });
});
