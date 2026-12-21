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

import { flushAssetStorePersistence, useAssetStore } from "./use-asset-store";
import { setActiveUserScope } from "@/shared/lib/user-scope";

describe("useAssetStore 严格持久化与重试", () => {
    beforeEach(() => {
        failWrites = false;
        memory.clear();
        setActiveUserScope("user-1");
        useAssetStore.setState({ assets: [], persistenceStatus: "idle", persistenceError: "" });
    });

    it("写入失败保留本地列表与 pending 队列并暴露 error，重试成功后落盘", async () => {
        failWrites = true;
        useAssetStore.getState().addAsset({ kind: "text", title: "本地文本", coverUrl: "", tags: [], data: { content: "hello" } });
        expect(useAssetStore.getState().assets).toHaveLength(1);

        await expect(flushAssetStorePersistence()).rejects.toThrow(/quota exceeded/);
        await vi.waitFor(() => expect(useAssetStore.getState().persistenceStatus).toBe("error"));
        expect(useAssetStore.getState().assets).toHaveLength(1);

        failWrites = false;
        await useAssetStore.getState().retryPersistence();
        expect(useAssetStore.getState().persistenceStatus).toBe("idle");
        const stored = [...memory.values()].join("");
        expect(stored).toContain("本地文本");
    });
});
