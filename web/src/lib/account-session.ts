"use client";

/**
 * 账号会话编排（对齐影策 applyUserSession 主路径）：
 * flush →（换用户时）清 RQ → 换 scope → reset sync → 清内存 → rehydrate → initializeRemoteUserDataSession。
 * 仅由 useUserStore 的 setSession / clearLocalSession 触发。
 */
import { captureUserSession, setActiveUserScope, withUserScopedPersistenceSuppressed, type UserSessionSnapshot } from "@/lib/user-scope";
import { appQueryClient } from "@/lib/query-client";

export type AccountSessionPayload = { token: string; userId: string } | null;

let boundUserId = "";
let sessionGeneration = 0;

function isCurrentGeneration(generation: number) {
    return generation === sessionGeneration;
}

async function resetAccountScopedMemory() {
    const [
        { clearResourceAccessCache },
        { clearLocalImageObjectUrls, clearStorageConfigCache },
        { clearLocalMediaObjectUrls },
        { clearResourceBlobCache },
        { useCanvasStore },
        { usePluginStore },
        { invalidateAgentSkillCache, useAgentSkillStore },
        { useAssetStore },
    ] = await Promise.all([
        import("@/services/resource-access"),
        import("@/services/image-storage"),
        import("@/services/local-media-object-urls"),
        import("@/services/resource-blob-cache"),
        import("@/stores/use-canvas-store"),
        import("@/stores/use-plugin-store"),
        import("@/stores/use-agent-skill-store"),
        import("@/stores/use-asset-store"),
    ]);
    withUserScopedPersistenceSuppressed(() => {
        clearResourceAccessCache();
        clearLocalImageObjectUrls();
        clearStorageConfigCache();
        clearLocalMediaObjectUrls();
        clearResourceBlobCache();
        useCanvasStore.setState({ projects: [], hydrated: false, saveStatusById: {}, saveDetailById: {} });
        usePluginStore.setState({ hydrated: false, installations: [], runtimeStatuses: {}, pluginStates: {} });
        invalidateAgentSkillCache();
        useAgentSkillStore.setState({ systemSkills: [], userSkills: [] });
        useAssetStore.setState({ assets: [], accountAssetsReady: false });
    });
}

async function switchUserStorageScope(userId: string | null, expectedSession: UserSessionSnapshot, isCurrent: () => boolean) {
    const { flushCanvasStorePersistence } = await import("@/stores/use-canvas-store");
    await flushCanvasStorePersistence();
    if (!isCurrent()) return false;
    const { clearLocalImageObjectUrls, clearStorageConfigCache } = await import("@/services/image-storage");
    const { clearLocalMediaObjectUrls } = await import("@/services/local-media-object-urls");
    const { clearResourceBlobCache } = await import("@/services/resource-blob-cache");
    const { clearResourceAccessCache } = await import("@/services/resource-access");
    clearLocalImageObjectUrls();
    clearStorageConfigCache();
    clearLocalMediaObjectUrls();
    clearResourceBlobCache();
    clearResourceAccessCache();
    if (!isCurrent()) return false;
    setActiveUserScope(userId, expectedSession);
    return true;
}

async function hydrateScopedStores(generation: number, userId: string) {
    const [{ useCanvasStore, CANVAS_STORE_KEY }, { usePluginStore, PLUGIN_STORE_KEY }, { useAssetStore }, { localForageStorage }] = await Promise.all([
        import("@/stores/use-canvas-store"),
        import("@/stores/use-plugin-store"),
        import("@/stores/use-asset-store"),
        import("@/lib/localforage-storage"),
    ]);
    if (!isCurrentGeneration(generation)) return;

    const [canvasSnap, pluginSnap] = await Promise.all([localForageStorage.getItem(CANVAS_STORE_KEY), localForageStorage.getItem(PLUGIN_STORE_KEY)]);
    if (!isCurrentGeneration(generation)) return;

    await Promise.all([useCanvasStore.persist.rehydrate(), usePluginStore.persist.rehydrate(), useAssetStore.persist.rehydrate()]);
    if (!isCurrentGeneration(generation)) return;

    if (canvasSnap == null && !userId) useCanvasStore.setState({ projects: [] });
    if (pluginSnap == null) usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });
    if (!userId) useAssetStore.setState({ accountAssetsReady: true });
}

/** 登录 / 登出 / 本地失效统一入口。payload 为 null 表示回到 guest。 */
export async function applyAccountSession(payload: AccountSessionPayload, expectedSession = captureUserSession(true)) {
    const generation = ++sessionGeneration;
    const nextUserId = payload?.userId || "";
    const previousUserId = boundUserId;

    if (payload && boundUserId === payload.userId) {
        setActiveUserScope(payload.userId, expectedSession);
        void import("@/services/pending-media-sync").then(({ installPendingMediaSync }) => installPendingMediaSync());
        void import("@/services/user-data-sync").then(({ installRemoteUserDataAutoSync, scheduleRemoteUserDataSync }) => {
            installRemoteUserDataAutoSync();
            scheduleRemoteUserDataSync();
        });
        return;
    }

    if (boundUserId) {
        const { useAssetStore } = await import("@/stores/use-asset-store");
        useAssetStore.getState().stopAccountAssetSync();
    }
    const [{ resetPendingMediaSync }, { resetRemoteUserDataSync }] = await Promise.all([
        import("@/services/pending-media-sync"),
        import("@/services/user-data-sync"),
    ]);
    resetPendingMediaSync();
    resetRemoteUserDataSync();

    if (previousUserId !== nextUserId) appQueryClient.clear();

    if (!(await switchUserStorageScope(payload?.userId || null, expectedSession, () => isCurrentGeneration(generation)))) return;
    if (!isCurrentGeneration(generation)) return;

    boundUserId = nextUserId;
    await resetAccountScopedMemory();
    await hydrateScopedStores(generation, nextUserId);
    if (!isCurrentGeneration(generation)) return;

    if (nextUserId && payload) {
        void import("@/services/pending-media-sync").then(({ installPendingMediaSync }) => installPendingMediaSync());
        void import("@/services/user-data-sync").then(async ({ installRemoteUserDataAutoSync, initializeRemoteUserDataSession, setRemoteUserDataSyncEnabled, syncRemoteUserData }) => {
            const { useAssetStore } = await import("@/stores/use-asset-store");
            installRemoteUserDataAutoSync();
            try {
                const { fetchUserConfig } = await import("@/services/api/user-config");
                const config = await fetchUserConfig(payload.token);
                const enabled = config.syncCapabilities?.userData === true;
                setRemoteUserDataSyncEnabled(enabled);
                const { useCanvasStore } = await import("@/stores/use-canvas-store");
                useCanvasStore.getState().setSyncEnabled(enabled);
                if (!enabled || !isCurrentGeneration(generation)) {
                    useAssetStore.setState({ accountAssetsReady: true });
                    return;
                }
                await initializeRemoteUserDataSession(nextUserId);
                if (!isCurrentGeneration(generation)) return;
                await syncRemoteUserData(nextUserId).catch(() => undefined);
            } catch {
                useAssetStore.setState({ accountAssetsReady: true });
            }
        });
    }
}

