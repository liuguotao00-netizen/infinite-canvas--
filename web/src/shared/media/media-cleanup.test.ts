// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

const mediaKeys = vi.hoisted(() => ({
    listKeys: vi.fn<() => Promise<string[]>>(),
    removeItems: vi.fn<(keys: readonly string[], batchSize?: number) => Promise<void>>(),
    iterate: vi.fn(),
}));
const imageKeys = vi.hoisted(() => ({
    listKeys: vi.fn<() => Promise<string[]>>(),
    removeItems: vi.fn<(keys: readonly string[], batchSize?: number) => Promise<void>>(),
    iterate: vi.fn(),
}));

vi.mock("@/shared/media/media-store", () => ({
    mediaBlobStore: {
        listKeys: () => mediaKeys.listKeys(),
        removeItems: (keys: readonly string[], batchSize?: number) => mediaKeys.removeItems(keys, batchSize),
        iterate: (...args: unknown[]) => mediaKeys.iterate(...args),
        getItem: vi.fn(),
        setItem: vi.fn(),
        removeItem: vi.fn(),
    },
    imageBlobStore: {
        listKeys: () => imageKeys.listKeys(),
        removeItems: (keys: readonly string[], batchSize?: number) => imageKeys.removeItems(keys, batchSize),
        iterate: (...args: unknown[]) => imageKeys.iterate(...args),
        getItem: vi.fn(),
        setItem: vi.fn(),
        removeItem: vi.fn(),
    },
    imagePreviewStore: {
        getItem: vi.fn(),
        setItem: vi.fn(),
        removeItem: vi.fn(),
        listKeys: vi.fn(async () => []),
        removeItems: vi.fn(async () => undefined),
    },
    isPermanentUploadError: () => false,
}));

vi.mock("@/shared/lib/user-scope", () => ({
    getActiveUserScope: () => "user-a",
    scopedIdbKey: (k: string) => `user-a:${k}`,
    isScopedIdbKey: (k: string) => k.startsWith("user-a:"),
    bareIdbKey: (k: string) => k.replace(/^user-a:/, ""),
}));

import { cleanupUnusedMedia } from "./file-storage";
import { cleanupUnusedImages } from "./image-storage";

describe("cleanupUnusedMedia / cleanupUnusedImages 防 OOM 清理 (HIGH-32)", () => {
    beforeEach(() => {
        mediaKeys.listKeys.mockReset();
        mediaKeys.removeItems.mockReset().mockResolvedValue(undefined);
        mediaKeys.iterate.mockReset();
        imageKeys.listKeys.mockReset();
        imageKeys.removeItems.mockReset().mockResolvedValue(undefined);
        imageKeys.iterate.mockReset();
    });

    it("cleanupUnusedMedia 仅走 listKeys + 分批 removeItems，绝不调用 iterate 加载 Blob", async () => {
        const stale = Array.from({ length: 65 }, (_, i) => `video:user-a:stale-${i}`);
        mediaKeys.listKeys.mockResolvedValue([
            "video:user-a:used-1",
            "video:user-b:other-account",
            "resource:res-1",
            ...stale,
        ]);

        await cleanupUnusedMedia({ nodes: [{ storageKey: "video:user-a:used-1" }] });

        expect(mediaKeys.listKeys).toHaveBeenCalledTimes(1);
        expect(mediaKeys.iterate).not.toHaveBeenCalled();
        expect(mediaKeys.removeItems).toHaveBeenCalledTimes(2);
        expect(mediaKeys.removeItems.mock.calls[0]?.[0]).toHaveLength(50);
        expect(mediaKeys.removeItems.mock.calls[1]?.[0]).toHaveLength(15);
        const deleted = mediaKeys.removeItems.mock.calls.flatMap((call) => call[0]);
        expect(deleted).not.toContain("video:user-a:used-1");
        expect(deleted).not.toContain("video:user-b:other-account");
        expect(deleted).not.toContain("resource:res-1");
    });

    it("cleanupUnusedImages 仅走 listKeys + 分批 removeItems，绝不调用 iterate 加载 Blob", async () => {
        const stale = Array.from({ length: 55 }, (_, i) => `image:user-a:stale-${i}`);
        imageKeys.listKeys.mockResolvedValue([
            "image:user-a:used-1",
            "image:user-b:other-account",
            ...stale,
        ]);

        await cleanupUnusedImages({ nodes: [{ storageKey: "image:user-a:used-1" }] });

        expect(imageKeys.listKeys).toHaveBeenCalledTimes(1);
        expect(imageKeys.iterate).not.toHaveBeenCalled();
        expect(imageKeys.removeItems).toHaveBeenCalledTimes(2);
        expect(imageKeys.removeItems.mock.calls[0]?.[0]).toHaveLength(50);
        expect(imageKeys.removeItems.mock.calls[1]?.[0]).toHaveLength(5);
        const deleted = imageKeys.removeItems.mock.calls.flatMap((call) => call[0]);
        expect(deleted).not.toContain("image:user-a:used-1");
        expect(deleted).not.toContain("image:user-b:other-account");
    });
});
