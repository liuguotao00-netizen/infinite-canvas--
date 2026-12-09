"use client";

import { useEffect, useRef } from "react";

import { fetchUserConfig } from "@/services/api/user-config";
import { useUserStore } from "@/stores/use-user-store";

/** 用户区：根据账号配置启用画布云端同步，并在「重新登录」后尝试拉取远程项目 */
export function useAccountCanvasSync() {
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);
    const wasLoggedOutRef = useRef(false);

    useEffect(() => {
        if (!isReady) return;
        if (!user) {
            wasLoggedOutRef.current = true;
            return;
        }

        const syncCanvasAfterLogin = wasLoggedOutRef.current;
        const token = useUserStore.getState().token;
        if (!token) return;

        wasLoggedOutRef.current = false;

        let canceled = false;
        void fetchUserConfig(token)
            .then(async (config) => {
                if (canceled) return;
                const syncEnabled = config.syncCapabilities?.userData === true;
                const { useCanvasStore } = await import("@/app/(user)/canvas/stores/use-canvas-store");
                const canvasStore = useCanvasStore.getState();
                canvasStore.setSyncEnabled(syncEnabled);
                if (syncCanvasAfterLogin && syncEnabled && canvasStore.hydrated) {
                    void canvasStore.syncWithRemote(token, true);
                }
            })
            .catch(() => undefined);

        return () => {
            canceled = true;
        };
    }, [isReady, user]);
}