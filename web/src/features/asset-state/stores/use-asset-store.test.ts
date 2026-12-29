import { beforeEach, describe, expect, it, vi } from "vitest";

let failWrites = false;
const memory = new Map<string, string>();
vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: () => ({
        getItem: async (key: string) => memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            if (failWrites) throw new Error("quota exceeded");
            memory.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            memory.delete(key);
        },
    }),
    indexedDbStorage: {
        getItem: async () => null,
        setItem: async () => undefined,
        removeItem: async () => undefined,
    },
}));
vi.mock("@/shared/media/image-storage", () => ({
    cleanupUnusedImages: vi.fn(async () => undefined),
    resolveImageUrl: vi.fn(async (_key: string, fallback: string) => fallback),
    uploadImage: vi.fn(),
    clearLocalImageObjectUrls: vi.fn(),
}));
vi.mock("@/shared/media/file-storage", () => ({
    cleanupUnusedMedia: vi.fn(async () => undefined),
    resolveMediaUrl: vi.fn(async (_key: string, fallback: string) => fallback),
}));
vi.mock("@/shared/stores/use-agent-skill-store", () => ({
    loadLocalAgentSkills: vi.fn(async () => []),
    useAgentSkillStore: { getState: () => ({ loadSkills: vi.fn(), systemSkills: [], userSkills: [] }) },
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: { getState: () => ({ user: { id: "user-1" } }) },
}));
vi.mock("@/shared/lib/canvas-projects-provider", () => ({ getCanvasAssetReferences: () => ({ referencedAssetIds: () => [], referencedStorageKeys: () => [] }) }));

import { assetStatePort, flushAssetStorePersistence, useAssetStore } from "./use-asset-store";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import type { Asset } from "@/shared/types/asset";

function readStoredDocument() {
    const raw = memory.get("mfncanvas:asset_store");
    return raw ? JSON.parse(raw) : null;
}

function remoteTextAsset(id: string, title = id, updatedAt = "2026-12-29T10:00:00.000Z"): Asset {
    return {
        id,
        kind: "text",
        title,
        coverUrl: "",
        tags: [],
        category: "material",
        status: "confirmed",
        source: "Canvas",
        createdAt: "2026-12-29T10:00:00.000Z",
        updatedAt,
        data: { content: title },
    };
}

describe("useAssetStore 严格持久化与显式墓碑语义", () => {
    beforeEach(async () => {
        failWrites = false;
        memory.clear();
        setActiveUserScope("user-1");
        useAssetStore.setState({ assets: [], persistenceStatus: "idle", persistenceError: "" });
        await flushAssetStorePersistence();
        memory.clear();
        await assetStatePort.readTombstones("user-1");
    });

    it("写入失败保留本地列表与 pending 队列并暴露 error，重试成功后落盘且不丢 deletedIds/evictedIds/clearTombstoneIds 意图", async () => {
        const keepId = useAssetStore.getState().addAsset({ kind: "text", title: "本地文本", coverUrl: "", tags: [], data: { content: "hello" } });
        const tempId = useAssetStore.getState().addAsset({ kind: "text", title: "待换绑临时素材", coverUrl: "", tags: [], data: { content: "tmp" } });
        await flushAssetStorePersistence();

        // 预埋一条历史误写墓碑，验证失败后重试仍能经 clearTombstoneIds 洗净。
        const polluted = readStoredDocument();
        polluted.tombstones.assets["ua-heal-retry"] = 99;
        memory.set("mfncanvas:asset_store", JSON.stringify(polluted));
        await assetStatePort.readTombstones("user-1");

        failWrites = true;
        useAssetStore.getState().addAsset({ kind: "text", title: "待重试文本", coverUrl: "", tags: [], data: { content: "retry" } });
        assetStatePort.adoptCanonicalAsset(tempId, remoteTextAsset("ua-canon-retry", "规范素材"));
        assetStatePort.hydrateRemoteAssets([remoteTextAsset("ua-heal-retry", "自愈存活素材")]);
        await expect(useAssetStore.getState().removeAssets([keepId])).rejects.toThrow(/quota exceeded/);
        await vi.waitFor(() => expect(useAssetStore.getState().persistenceStatus).toBe("error"));

        failWrites = false;
        await useAssetStore.getState().retryPersistence();
        expect(useAssetStore.getState().persistenceStatus).toBe("idle");
        const stored = readStoredDocument();
        expect(stored.state.assets.map((item: Asset) => item.id).sort()).toContain("ua-canon-retry");
        expect(stored.state.assets.map((item: Asset) => item.id).sort()).toContain("ua-heal-retry");
        expect(stored.state.assets.map((item: Asset) => item.title)).toContain("待重试文本");
        expect(stored.state.assets.some((item: Asset) => item.id === keepId || item.id === tempId)).toBe(false);
        expect(stored.tombstones.assets[keepId]).toBeGreaterThan(0);
        // evictedIds（tempId）绝不写墓碑，clearTombstoneIds（ua-heal-retry）已被洗净。
        expect(stored.tombstones.assets[tempId]).toBeUndefined();
        expect(stored.tombstones.assets["ua-heal-retry"]).toBeUndefined();
    });

    it("applyRemoteRevisions 淘汰已同步缓存绝不写墓碑，并自动洗净历史误写墓碑", async () => {
        const localId = useAssetStore.getState().addAsset({ kind: "text", title: "本地草稿", coverUrl: "", tags: [], data: { content: "a" } });
        await flushAssetStorePersistence();

        // 模拟旧版本污染产生的历史误写墓碑（如 Chrome 中已存在的 13 条 ua-... 脏墓碑）。
        const polluted = readStoredDocument();
        polluted.tombstones.assets["ua-legacy-polluted"] = 193;
        polluted.tombstones.assets["real-deleted"] = 50;
        memory.set("mfncanvas:asset_store", JSON.stringify(polluted));
        await assetStatePort.readTombstones("user-1");
        expect(assetStatePort.getTombstones("user-1")["ua-legacy-polluted"]).toBe(193);

        await assetStatePort.applyRemoteRevisions([
            { id: localId, updatedAt: new Date(Date.now() + 60_000).toISOString() },
            { id: "ua-legacy-polluted", updatedAt: "2026-12-29T12:00:00.000Z" },
        ]);

        expect(useAssetStore.getState().assets).toEqual([]);
        expect(useAssetStore.getState().accountAssetsReady).toBe(true);
        const stored = readStoredDocument();
        expect(stored.state.assets).toEqual([]);
        expect(stored.tombstones.assets[localId]).toBeUndefined();
        expect(stored.tombstones.assets["ua-legacy-polluted"]).toBeUndefined();
        expect(stored.tombstones.assets["real-deleted"]).toBe(50);
        expect(assetStatePort.getTombstones("user-1")).toEqual({ "real-deleted": 50 });
    });

    it("adoptCanonicalAsset 将临时 ID 换绑为云端规范 ID 时绝不写墓碑", async () => {
        const tempId = useAssetStore.getState().addAsset({ kind: "text", title: "临时草稿", coverUrl: "", tags: [], data: { content: "same" } });
        await flushAssetStorePersistence();

        const canonical = remoteTextAsset("ua-canonical-1", "云端规范素材");
        assetStatePort.adoptCanonicalAsset(tempId, canonical);
        await flushAssetStorePersistence();

        expect(useAssetStore.getState().assets.map((item) => item.id)).toEqual(["ua-canonical-1"]);
        const stored = readStoredDocument();
        expect(stored.state.assets.map((item: Asset) => item.id)).toEqual(["ua-canonical-1"]);
        expect(stored.tombstones.assets).toEqual({});
    });

    it("removeAssets 删除缓存内和未缓存的云端 ID 均写墓碑，hydrateRemoteAssets 云端存活回填立清脏墓碑", async () => {
        await assetStatePort.removeAssets(["ua-uncached-deleted"]);
        expect(assetStatePort.getTombstones("user-1")["ua-uncached-deleted"]).toBeGreaterThan(0);
        expect(readStoredDocument().tombstones.assets["ua-uncached-deleted"]).toBeGreaterThan(0);

        assetStatePort.hydrateRemoteAssets([remoteTextAsset("ua-uncached-deleted", "云端仍存活")]);
        // 落盘前同步镜像已立即移除该墓碑，落盘后持久化也彻底清零。
        expect(assetStatePort.getTombstones("user-1")["ua-uncached-deleted"]).toBeUndefined();
        await flushAssetStorePersistence();
        expect(readStoredDocument().tombstones.assets["ua-uncached-deleted"]).toBeUndefined();
        expect(readStoredDocument().state.assets.map((item: Asset) => item.id)).toEqual(["ua-uncached-deleted"]);
    });
});
