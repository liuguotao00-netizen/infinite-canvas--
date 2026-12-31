import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AuthUser } from "@/shared/api/auth";

const calls: string[] = [];
const setActiveUserScope = vi.fn((userId: string | null) => {
    calls.push(`scope:${userId || "guest"}`);
});
const flushCanvasStorePersistence = vi.fn(async () => {
    calls.push("flushCanvas");
});
const flushAssetStorePersistence = vi.fn(async () => {
    calls.push("flushAsset");
});
const cancelQueries = vi.fn(async () => {
    calls.push("queryCancel");
});
const clearQueries = vi.fn(() => {
    calls.push("queryClear");
});
const clearCanvasVideoPreviewCache = vi.fn(() => {
    calls.push("clearVideoPreview");
});
const clearAllCanvasTransientState = vi.fn(() => {
    calls.push("clearCanvasTransient");
});
const clearClientDiagnostics = vi.fn(() => {
    calls.push("clearClientDiagnostics");
});
const canvasSetState = vi.fn(() => {
    calls.push("resetCanvasMemory");
});
const resetKnowledgeStoreForAccountSwitch = vi.fn((scope?: string) => {
    calls.push(`resetKnowledge:${scope ?? "empty"}`);
});

vi.mock("@/shared/lib/client-diagnostics", () => ({
    clearClientDiagnostics: () => clearClientDiagnostics(),
}));

vi.mock("@/shared/lib/query-client", () => ({
    appQueryClient: {
        cancelQueries: () => cancelQueries(),
        clear: () => clearQueries(),
        invalidateQueries: vi.fn(),
    },
}));
vi.mock("@/shared/lib/indexed-db-storage", () => ({
    indexedDbStorage: { getItem: vi.fn(async () => null), setItem: vi.fn(), removeItem: vi.fn() },
}));
vi.mock("@/shared/lib/user-scope", () => ({
    captureUserSession: () => ({ scope: "guest", userId: "", version: 1, signal: new AbortController().signal }),
    getActiveUserScope: () => "guest",
    setActiveUserScope: (...args: unknown[]) => (setActiveUserScope as (...a: unknown[]) => void)(...args),
    setAccountOperationsAccepted: vi.fn(),
    withUserScopedPersistenceSuppressed: <T,>(fn: () => T) => fn(),
}));
vi.mock("@/shared/api/resource-access", () => ({ clearResourceAccessCache: vi.fn() }));
vi.mock("@/shared/api/user-config", () => ({ fetchUserConfig: vi.fn(async () => ({ modelConfig: null, syncCapabilities: { userData: false } })) }));
vi.mock("@/shared/media/image-storage", () => ({ clearLocalImageObjectUrls: vi.fn(), clearStorageConfigCache: vi.fn() }));
vi.mock("@/shared/media/local-media-object-urls", () => ({ clearLocalMediaObjectUrls: vi.fn() }));
vi.mock("@/shared/media/pending-media-sync", () => ({ installPendingMediaSync: vi.fn(), resetPendingMediaSync: vi.fn() }));
vi.mock("@/shared/media/resource-blob-cache", () => ({ clearResourceBlobCache: vi.fn() }));
vi.mock("@/shared/stores/use-agent-skill-store", () => ({
    invalidateAgentSkillCache: vi.fn(),
    useAgentSkillStore: { setState: vi.fn() },
}));
vi.mock("@/shared/stores/use-knowledge-store", () => ({
    resetKnowledgeStoreForAccountSwitch: (...args: unknown[]) =>
        (resetKnowledgeStoreForAccountSwitch as (...a: unknown[]) => void)(...args),
}));
vi.mock("@/features/asset-state", () => ({
    flushAssetStorePersistence: () => flushAssetStorePersistence(),
    useAssetStore: { setState: vi.fn(), getState: () => ({ assets: [], stopAccountAssetSync: vi.fn() }), persist: { rehydrate: vi.fn(async () => undefined) } },
}));
vi.mock("@/features/canvas", () => ({
    CANVAS_STORE_KEY: "canvas-key",
    clearAllCanvasTransientState: () => clearAllCanvasTransientState(),
    clearAllUploadPreviews: vi.fn(),
    clearCanvasVideoPreviewCache: () => clearCanvasVideoPreviewCache(),
    flushCanvasStorePersistence: () => flushCanvasStorePersistence(),
    useCanvasStore: {
        setState: (...args: unknown[]) => (canvasSetState as (...a: unknown[]) => void)(...args),
        getState: () => ({ setSyncEnabled: vi.fn() }),
        persist: { rehydrate: vi.fn(async () => undefined) },
    },
}));
vi.mock("@/shared/lib/model-config-pure", () => ({ CONFIG_STORE_KEY: "config-key", defaultConfig: {} }));
vi.mock("@/shared/lib/model-config-persist", () => ({ sanitizeModelConfigPatch: () => ({}) }));
const configSetState = vi.fn();
const loadPublicSettings = vi.fn(async () => undefined);
vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: {
        setState: (...args: unknown[]) => configSetState(...args),
        getState: () => ({ loadPublicSettings }),
        persist: { rehydrate: vi.fn(async () => undefined) },
    },
}));
vi.mock("@/shared/stores/use-plugin-store", () => ({
    PLUGIN_STORE_KEY: "plugin-key",
    usePluginStore: { setState: vi.fn(), persist: { rehydrate: vi.fn(async () => undefined) } },
}));
vi.mock("@/shared/lib/generation-operation-keys", () => ({ resetGenerationOperationKeyMemory: vi.fn() }));
vi.mock("@/shared/lib/generation-history-tombstones", () => ({ resetGenerationHistoryTombstoneMemory: vi.fn() }));
vi.mock("@/shared/lib/storage-events", () => ({ STORAGE_PERSISTENCE_FAILED_EVENT: "storage-persistence-failed" }));

const sync = {
    initializeRemoteUserDataSession: vi.fn(async () => undefined),
    installRemoteUserDataAutoSync: vi.fn(),
    resetRemoteUserDataSync: vi.fn(),
    scheduleRemoteUserDataSync: vi.fn(),
    setRemoteUserDataSyncEnabled: vi.fn(),
    syncRemoteUserData: vi.fn(async () => undefined),
};

describe("account-session 切号顺序", () => {
    beforeEach(() => {
        calls.length = 0;
        setActiveUserScope.mockClear();
        flushCanvasStorePersistence.mockClear();
        flushAssetStorePersistence.mockClear();
        cancelQueries.mockClear();
        clearQueries.mockClear();
        clearCanvasVideoPreviewCache.mockClear();
        clearAllCanvasTransientState.mockClear();
        clearClientDiagnostics.mockClear();
        canvasSetState.mockClear();
        flushCanvasStorePersistence.mockImplementation(async () => {
            calls.push("flushCanvas");
        });
        flushAssetStorePersistence.mockImplementation(async () => {
            calls.push("flushAsset");
        });
        configSetState.mockClear();
        loadPublicSettings.mockClear();
    });

    it("登出或会话失效切回 guest 时保留全站 publicSettings.site.homeBanners，仅清空账号渠道列表", async () => {
        const { applyAccountSession, bindAccountSession } = await import("./account-session");
        bindAccountSession(sync);
        await applyAccountSession(null, undefined, "expired");
        const updaterCall = configSetState.mock.calls.find(([arg]) => typeof arg === "function");
        expect(updaterCall).toBeTruthy();
        const next = (updaterCall![0] as (prev: unknown) => Record<string, unknown>)({
            publicSettings: {
                site: { homeBanners: [{ imageUrl: "/banners/88.webp", alt: "b1", enabled: true }] },
                auth: { allowRegister: true, sms: { enabled: false }, legal: { termsUrl: "", privacyUrl: "" } },
                modelChannel: { channels: [{ id: "ch-private" }], systemPrompt: "", systemPrompts: {} },
            },
        }) as { publicSettings: { site: { homeBanners: unknown[] }; modelChannel: { channels: unknown[] } } };
        expect(next.publicSettings.site.homeBanners).toHaveLength(1);
        expect(next.publicSettings.modelChannel.channels).toEqual([]);
    });

    it("切换账号第一步同步取消并清空 Query 且立刻清空账号内存，再 flush 本地队列并切 storage scope", async () => {
        const { applyAccountSession, bindAccountSession } = await import("./account-session");
        bindAccountSession(sync);
        await applyAccountSession({ userId: "user-1" });
        expect(setActiveUserScope).toHaveBeenCalledWith("user-1", expect.anything());
        const cancelIdx = calls.indexOf("queryCancel");
        const clearIdx = calls.indexOf("queryClear");
        const resetVideoIdx = calls.indexOf("clearVideoPreview");
        const resetTransientIdx = calls.indexOf("clearCanvasTransient");
        const resetDiagnosticsIdx = calls.indexOf("clearClientDiagnostics");
        const resetCanvasIdx = calls.indexOf("resetCanvasMemory");
        const flushCanvasIdx = calls.indexOf("flushCanvas");
        const flushAssetIdx = calls.indexOf("flushAsset");
        const scopeIdx = calls.indexOf("scope:user-1");

        expect(cancelIdx).toBeGreaterThanOrEqual(0);
        expect(clearIdx).toBeGreaterThan(cancelIdx);
        expect(resetVideoIdx).toBeGreaterThan(clearIdx);
        expect(resetTransientIdx).toBeGreaterThan(clearIdx);
        expect(resetDiagnosticsIdx).toBeGreaterThan(clearIdx);
        expect(resetCanvasIdx).toBeGreaterThan(clearIdx);
        expect(canvasSetState).toHaveBeenCalledWith(expect.objectContaining({ projects: [], draftProjects: {} }));
        expect(resetKnowledgeStoreForAccountSwitch).toHaveBeenCalled();
        // 内存清理必须在异步 flushCanvasStorePersistence 之前同步完成。
        expect(flushCanvasIdx).toBeGreaterThan(resetCanvasIdx);
        expect(flushAssetIdx).toBeGreaterThan(flushCanvasIdx);
        expect(scopeIdx).toBeGreaterThan(flushAssetIdx);
    });

    it("主动切号时本地保存失败会抛出，不假装成功", async () => {
        flushCanvasStorePersistence.mockImplementation(async () => {
            throw new Error("quota exceeded");
        });
        const { applyAccountSession, bindAccountSession } = await import("./account-session");
        bindAccountSession(sync);
        await expect(applyAccountSession({ userId: "user-2" })).rejects.toThrow(/quota exceeded/);
    });

    it("主动切号保存失败时保留旧 scope，并提示可重试或导出", async () => {
        const events: string[] = [];
        const listener = (event: Event) => {
            events.push(String((event as CustomEvent<string>).detail || ""));
        };
        window.addEventListener("storage-persistence-failed", listener);
        const { applyAccountSession, bindAccountSession } = await import("./account-session");
        bindAccountSession(sync);
        await applyAccountSession({ userId: "user-keep" });
        setActiveUserScope.mockClear();
        flushCanvasStorePersistence.mockImplementation(async () => {
            throw new Error("quota exceeded");
        });
        await expect(applyAccountSession({ userId: "user-next" })).rejects.toThrow(/quota exceeded/);
        expect(setActiveUserScope).not.toHaveBeenCalled();
        expect(events.some((detail) => detail.includes("仍保留在本机") && detail.includes("导出"))).toBe(true);
        window.removeEventListener("storage-persistence-failed", listener);
    });

    it("新账号已切 Cookie 但 switchUserStorageScope 落盘失败时，严禁回滚 Zustand user 为旧账号，改清空至安全态并重载对齐", async () => {
        const reload = vi.fn();
        const { bindAccountSession } = await import("./account-session");
        const { useUserStore } = await import("@/shared/stores/use-user-store");
        const { currentAccountId } = await import("@/shared/auth/session-snapshot");

        bindAccountSession(sync, { reload });
        const userA = { id: "user-a", username: "alice", role: "user" } as AuthUser;
        const userB = { id: "user-b", username: "bob", role: "user" } as AuthUser;

        useUserStore.getState().setSession(userA);
        await new Promise((resolve) => setTimeout(resolve, 0));
        expect(useUserStore.getState().user?.id).toBe("user-a");

        // 模拟切到账号 B 时旧账号落盘抛错。
        flushCanvasStorePersistence.mockImplementation(async () => {
            throw new Error("disk full");
        });
        useUserStore.getState().setSession(userB);
        await new Promise((resolve) => setTimeout(resolve, 10));

        // 严禁把 user 回滚为 userA（否则前端显 A、Cookie 是 B 彻底分裂）。
        expect(useUserStore.getState().user).toBeNull();
        expect(useUserStore.getState().status).toBe("guest");
        expect(currentAccountId()).toBe("");
        expect(reload).toHaveBeenCalledTimes(1);
    });
});
