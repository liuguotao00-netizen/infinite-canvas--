"use client";

import { useEffect, useRef } from "react";
import { App } from "antd";

import { isQwenEmbedForced, resolveQwenPortalOrigin } from "@/lib/qwen/config";
import { qwenHostBridge } from "@/lib/qwen/host-bridge";
import { exchangeQwenAuthorizationCode } from "@/services/api/auth";
import { useQwenEmbedStore } from "@/stores/use-qwen-embed-store";
import { useUserStore } from "@/stores/use-user-store";

function shouldBootstrapEmbed() {
    if (typeof window === "undefined") return false;
    if (window.location.pathname.startsWith("/qwen-portal")) return false;
    if (isQwenEmbedForced()) return true;
    try {
        return window.parent !== window;
    } catch {
        return true;
    }
}

export function QwenEmbedBootstrap() {
    const { message } = App.useApp();
    const setActive = useQwenEmbedStore((state) => state.setActive);
    const setReady = useQwenEmbedStore((state) => state.setReady);
    const setError = useQwenEmbedStore((state) => state.setError);
    const setHostConnected = useQwenEmbedStore((state) => state.setHostConnected);
    const setSession = useUserStore((state) => state.setSession);
    const started = useRef(false);

    useEffect(() => {
        if (started.current || !shouldBootstrapEmbed()) {
            setReady(true);
            return;
        }
        started.current = true;
        setActive(true);
        let canceled = false;

        void (async () => {
            try {
                await qwenHostBridge.connect({ portalOrigin: resolveQwenPortalOrigin() });
                if (canceled) return;
                setHostConnected(true);
                // 暂免登录：先不调 getAuthorizationCode / exchange，避免未签名包 CAPABILITY_UNSUPPORTED。
                // try {
                //     const authorizationCode = await qwenHostBridge.getAuthorizationCode();
                //     if (canceled) return;
                //     const session = await exchangeQwenAuthorizationCode({ authorizationCode });
                //     if (canceled) return;
                //     setSession(session.token, session.refreshToken, session.user);
                //     setError("");
                // } catch (authError) {
                //     if (canceled) return;
                //     const text = authError instanceof Error ? authError.message : String(authError);
                //     setError(text);
                //     message.warning(`千问免登暂不可用，请使用账号登录：${text}`);
                // }
                void exchangeQwenAuthorizationCode;
                void setSession;
                setError("");
                setReady(true);
            } catch (error) {
                if (canceled) return;
                const text = error instanceof Error ? error.message : String(error);
                setError(text);
                setReady(true);
                message.error(`千问宿主接入失败：${text}`);
            }
        })();

        return () => {
            canceled = true;
        };
    }, [message, setActive, setError, setHostConnected, setReady, setSession]);

    return null;
}
