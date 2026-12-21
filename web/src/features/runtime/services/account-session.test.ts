import { beforeEach, describe, expect, it, vi } from "vitest";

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

vi.mock("@/shared/lib/query-client", () => ({ appQueryClient: { clear: vi.fn(), invalidateQueries: vi.fn() } }));
vi.mock("@/shared/lib/indexed-db-storage", () => ({
    indexedDbStorage: { getItem: vi.fn(async () => null), setItem: vi.fn(), removeItem: vi.fn() },
}));
vi.mock("@/shared/lib/user-scope", () => ({
    captureUserSession: () => ({ scope: "guest", userId: "", version: 1, signal: new AbortController().signal }),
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
vi.mock("@/features/asset-state", () => ({
    flushAssetStorePersistence: () => flushAssetStorePersistence(),
    useAssetStore: { setState: vi.fn(), getState: () => ({ assets: [], stopAccountAssetSync: vi.fn() }), persist: { rehydrate: vi.fn(async () => undefined) } },
}));
vi.mock("@/features/canvas", () => ({
    CANVAS_STORE_KEY: "canvas-key",
    flushCanvasStorePersistence: () => flushCanvasStorePersistence(),
    useCanvasStore: { setState: vi.fn(), getState: () => ({ setSyncEnabled: vi.fn() }), persist: { rehydrate: vi.fn(async () => undefined) } },
}));
vi.mock("@/shared/lib/model-config-pure", () => ({ CONFIG_STORE_KEY: "config-key", defaultConfig: {} }));
vi.mock("@/shared/lib/model-config-persist", () => ({ sanitizeModelConfigPatch: () => ({}) }));
vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: { setState: vi.fn(), getState: () => ({}), persist: { rehydrate: vi.fn(async () => undefined) } },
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
        flushCanvasStorePersistence.mockImplementation(async () => {
            calls.push("flushCanvas");
        });
        flushAssetStorePersistence.mockImplementation(async () => {
            calls.push("flushAsset");
        });
    });

    it("切换账号前先 flush 本地队列，再切 storage scope", async () => {
        const { applyAccountSession, bindAccountSession } = await import("./account-session");
        bindAccountSession(sync);
        await applyAccountSession({ userId: "user-1" });
        expect(setActiveUserScope).toHaveBeenCalledWith("user-1", expect.anything());
        expect(calls.indexOf("flushCanvas")).toBeGreaterThanOrEqual(0);
        expect(calls.indexOf("flushAsset")).toBeGreaterThan(calls.indexOf("flushCanvas"));
        expect(calls.indexOf("scope:user-1")).toBeGreaterThan(calls.indexOf("flushAsset"));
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
});
