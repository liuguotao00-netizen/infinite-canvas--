import { describe, expect, it } from "vitest";

import type { Asset } from "@/shared/types/asset";
import { rebaseAssetSnapshot, type AssetStorageDocument } from "./asset-storage-revision";

function textAsset(id: string, title = id, updatedAt = "2026-12-29T10:00:00.000Z"): Asset {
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

function doc(assets: Asset[], tombstones: Record<string, number> = {}, storageRevision = 1): AssetStorageDocument {
    return {
        state: { assets },
        version: 0,
        storageRevision,
        tombstones: { assets: tombstones },
    };
}

describe("rebaseAssetSnapshot 显式操作语义", () => {
    it("仅 deletedIds 写入删除墓碑，即使目标 ID 未缓存在本地也能准确落墓碑", () => {
        const a1 = textAsset("a1");
        const next = rebaseAssetSnapshot({
            document: doc([a1], {}, 4),
            baseAssets: [a1],
            localAssets: [],
            baseRevision: 4,
            deletedIds: new Set(["a1", "remote-only-id"]),
        });

        expect(next.state.assets).toEqual([]);
        expect(next.tombstones.assets).toEqual({
            a1: 5,
            "remote-only-id": 5,
        });
    });

    it("evictedIds 淘汰已同步缓存或替换临时 ID 时，绝不写入删除墓碑，并保留另一标签页并发修改", () => {
        const baseA = textAsset("ua-1", "旧标题");
        const baseB = textAsset("ua-2", "旧标题 B");
        const tab2EditedB = textAsset("ua-2", "另一标签页刚改的标题", "2026-12-29T10:05:00.000Z");

        const next = rebaseAssetSnapshot({
            document: doc([baseA, tab2EditedB], {}, 10),
            baseAssets: [baseA, baseB],
            localAssets: [],
            baseRevision: 10,
            evictedIds: new Set(["ua-1", "ua-2"]),
        });

        // ua-1 未被并发修改，正常移出本地缓存且零墓碑；ua-2 有另一标签页的新编辑，予以保留。
        expect(next.state.assets.map((item) => item.id)).toEqual(["ua-2"]);
        expect(next.state.assets[0]?.title).toBe("另一标签页刚改的标题");
        expect(next.tombstones.assets).toEqual({});
    });

    it("未声明 deletedIds 的本地数组移出绝不隐式猜删写墓碑", () => {
        const a1 = textAsset("ua-implicit");
        const next = rebaseAssetSnapshot({
            document: doc([a1], {}, 2),
            baseAssets: [a1],
            localAssets: [],
            baseRevision: 2,
        });

        expect(next.state.assets).toEqual([]);
        expect(next.tombstones.assets).toEqual({});
    });

    it("clearTombstoneIds 强制清除历史误写墓碑并放行云端存活素材写入", () => {
        const alive = textAsset("ua-alive", "云端存活素材");
        const next = rebaseAssetSnapshot({
            document: doc([], { "ua-alive": 193, "ua-alive-no-local": 193, "real-deleted": 50 }, 193),
            baseAssets: [],
            localAssets: [alive],
            baseRevision: 100,
            clearTombstoneIds: new Set(["ua-alive", "ua-alive-no-local"]),
        });

        expect(next.state.assets.map((item) => item.id)).toEqual(["ua-alive"]);
        expect(next.tombstones.assets).toEqual({ "real-deleted": 50 });
    });

    it("常规写入仍尊重其他标签页在 baseRevision 之后写入的显式删除墓碑", () => {
        const staleEdit = textAsset("ua-deleted", "旧标签页迟到的修改");
        const next = rebaseAssetSnapshot({
            document: doc([], { "ua-deleted": 8 }, 8),
            baseAssets: [],
            localAssets: [staleEdit],
            baseRevision: 5,
        });

        expect(next.state.assets).toEqual([]);
        expect(next.tombstones.assets).toEqual({ "ua-deleted": 8 });
    });
});
