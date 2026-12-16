"use client";

/**
 * 账号会话编排（对齐影策 applyUserSession 主路径）：
 * flush →（换用户时）清 RQ → 换 scope → 清内存 → rehydrate → 无快照强制空。
 * 仅由 useUserStore 的 setSession / clearLocalSession 触发。
 */
import { captureUserSession, setActiveUserScope, withUserScopedPersistenceSuppressed, type UserSessionSnapshot } from "@/lib/user-scope";
import { appQueryClient } from "@/lib/query-client";
import { useAssetStore } from "@/stores/use-asset-store";

export type AccountSessionPayload = { token: string; userId: string } | null;

let boundUserId = "";
let sessionGeneration = 0;

function isCurrentGeneration(generation: number) {
    return generation === sessionGeneration;
}

function resetAccountScopedMemory() {
    withUserScopedPersistenceSuppressed(() => {
        void import("@/services/image-storage").then(({ clearLocalImageObjectUrls, clearStorageConfigCache }) => {
            clearLocalImageObjectUrls();
            clearStorageConfigCache();
        });
        void import("@/services/file-storage").then(({ clearLocalMediaObjectUrls, clearStorageConfigCache }) => {
            clearLocalMediaObjectUrls();
            clearStorageConfigCache();
        });
        void import("@/app/(user)/canvas/stores/use-canvas-store").then(({ useCanvasStore }) => {
            useCanvasStore.setState({ projects: [], hydrated: false, saveStatusById: {} });
        });
        void import("@/stores/use-plugin-store").then(({ usePluginStore }) => {
            usePluginStore.setState({ hydrated: false, installations: [], runtimeStatuses: {}, pluginStates: {} });
        });
        void import("@/stores/use-agent-skill-store").then(({ invalidateAgentSkillCache, useAgentSkillStore }) => {
            invalidateAgentSkillCache();
            useAgentSkillStore.setState({ systemSkills: [], userSkills: [] });
        });
        useAssetStore.setState({ assets: [], accountAssetsReady: false });
    });
}

async function switchUserStorageScope(userId: string | null, expectedSession: UserSessionSnapshot, isCurrent: () => boolean) {
    const { flushCanvasStorePersistence } = await import("@/app/(user)/canvas/stores/use-canvas-store");
    await flushCanvasStorePersistence();
    if (!isCurrent()) return false;
    const { clearLocalImageObjectUrls, clearStorageConfigCache: clearImageConfig } = await import("@/services/image-storage");
    const { clearLocalMediaObjectUrls, clearStorageConfigCache: clearMediaConfig } = await import("@/services/file-storage");
    clearLocalImageObjectUrls();
    clearImageConfig();
    clearLocalMediaObjectUrls();
    clearMediaConfig();
    if (!isCurrent()) return false;
    setActiveUserScope(userId, expectedSession);
    return true;
}

async function hydrateScopedStores(generation: number, userId: string) {
    const [{ useCanvasStore, CANVAS_STORE_KEY }, { usePluginStore, PLUGIN_STORE_KEY }, { localForageStorage }] = await Promise.all([
        import("@/app/(user)/canvas/stores/use-canvas-store"),
        import("@/stores/use-plugin-store"),
        import("@/lib/localforage-storage"),
    ]);
    if (!isCurrentGeneration(generation)) return;

    const [canvasSnap, pluginSnap] = await Promise.all([localForageStorage.getItem(CANVAS_STORE_KEY), localForageStorage.getItem(PLUGIN_STORE_KEY)]);
    if (!isCurrentGeneration(generation)) return;

    await Promise.all([useCanvasStore.persist.rehydrate(), usePluginStore.persist.rehydrate()]);
    if (!isCurrentGeneration(generation)) return;

    if (canvasSnap == null) useCanvasStore.setState({ projects: [] });
    if (pluginSnap == null) usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });

    if (userId) {
        const token = (await import("@/stores/use-user-store")).useUserStore.getState().token;
        if (token) void useAssetStore.getState().hydrateAccountAssets(token);
    }
}

/** 登录 / 登出 / 本地失效统一入口。payload 为 null 表示回到 guest。 */
export async function applyAccountSession(payload: AccountSessionPayload, expectedSession = captureUserSession(true)) {
    const generation = ++sessionGeneration;
    const nextUserId = payload?.userId || "";
    const previousUserId = boundUserId;

    if (payload && boundUserId === payload.userId) {
        setActiveUserScope(payload.userId, expectedSession);
        useAssetStore.getState().rebindAccountAssetToken(payload.token);
        return;
    }

    if (boundUserId) useAssetStore.getState().stopAccountAssetSync();

    if (previousUserId !== nextUserId) appQueryClient.clear();

    if (!(await switchUserStorageScope(payload?.userId || null, expectedSession, () => isCurrentGeneration(generation)))) return;
    if (!isCurrentGeneration(generation)) return;

    boundUserId = nextUserId;
    resetAccountScopedMemory();
    await hydrateScopedStores(generation, nextUserId);
}

/** @deprecated 使用 applyAccountSession */
export function establishAccountSession(token: string, userId: string) {
    void applyAccountSession({ token, userId });
}

/** @deprecated 使用 applyAccountSession(null) */
export function clearAccountSession() {
    void applyAccountSession(null);
}
