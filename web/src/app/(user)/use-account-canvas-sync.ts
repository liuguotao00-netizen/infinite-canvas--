"use client";

import { useEffect } from "react";

import { fetchUserConfig } from "@/services/api/user-config";
import { useUserStore } from "@/stores/use-user-store";

/** 用户区：根据账号配置启用画布云端同步。会话 hydrate 只由 applyAccountSession 拉一次 snapshot。 */
export function useAccountCanvasSync() {
    const user = useUserStore((state) => state.user);
    const isReady = useUserStore((state) => state.isReady);

    useEffect(() => {
        if (!isReady || !user) return;
        const token = useUserStore.getState().token;
        if (!token) return;

        let canceled = false;
        void fetchUserConfig(token)
            .then(async (config) => {
                if (canceled) return;
                const syncEnabled = config.syncCapabilities?.userData === true;
                const [{ useCanvasStore }, sync] = await Promise.all([
                    import("@/app/(user)/canvas/stores/use-canvas-store"),
                    import("@/services/user-data-sync"),
                ]);
                useCanvasStore.getState().setSyncEnabled(syncEnabled);
                sync.setRemoteUserDataSyncEnabled(syncEnabled);
                sync.installRemoteUserDataAutoSync();
            })
            .catch(() => undefined);

        return () => {
            canceled = true;
        };
    }, [isReady, user]);
}
