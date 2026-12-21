import { describe, expect, it } from "vitest";

import {
    isResourceUrl,
    resolveResourceUrl,
    resolveResourceVariantUrl,
    resourceFileUrl,
    resourceIdFromStorageKey,
    resourceIdFromUrl,
    resourceStorageKey,
    withResourceProxy,
} from "@/shared/api/resources";

describe("shared/api/resources", () => {
    it("在 storageKey、裸 ID、UUID 与同源文件 URL 之间稳定解析资源 ID", () => {
        const id = "0123456789abcdef0123456789abcdef";
        expect(resourceStorageKey(id)).toBe(`resource:${id}`);
        expect(resourceIdFromStorageKey(resourceStorageKey(id))).toBe(id);
        expect(resourceIdFromStorageKey(id)).toBe(id);
        expect(resourceIdFromStorageKey("01234567-89ab-cdef-0123-456789abcdef")).toBe("01234567-89ab-cdef-0123-456789abcdef");
        expect(resourceIdFromStorageKey("not-a-resource")).toBe("");
        expect(resourceIdFromUrl(`/api/resources/${id}/file?variant=playback`)).toBe(id);
        expect(resourceIdFromUrl("https://example.com/other")).toBe("");
    });

    it("生成资源文件地址并保留查询参数语义", () => {
        expect(resourceFileUrl("res-1")).toBe("/api/resources/res-1/file");
        expect(resourceFileUrl("res-1", "playback")).toBe("/api/resources/res-1/file?variant=playback");
        expect(resourceFileUrl("res-1", "original", { proxy: true, download: true })).toBe("/api/resources/res-1/file?proxy=1&download=1");
        expect(resolveResourceUrl("resource:res-2", "/fallback")).toBe("/api/resources/res-2/file");
        expect(resolveResourceVariantUrl("resource:res-2", "playback", "/fallback")).toBe("/api/resources/res-2/file?variant=playback");
        expect(resolveResourceUrl("missing", "/fallback")).toBe("/fallback");
    });

    it("仅对同源资源文件地址追加 proxy=1 且不重复添加", () => {
        expect(withResourceProxy("/api/resources/res-1/file")).toBe("/api/resources/res-1/file?proxy=1");
        expect(withResourceProxy("/api/resources/res-1/file?variant=playback")).toBe("/api/resources/res-1/file?variant=playback&proxy=1");
        expect(withResourceProxy("/api/resources/res-1/file?proxy=1")).toBe("/api/resources/res-1/file?proxy=1");
        expect(withResourceProxy("https://cdn.example.com/a.png")).toBe("https://cdn.example.com/a.png");
    });

    it("识别资源地址时忽略 query/hash", () => {
        expect(isResourceUrl("/api/resources/res-1/file?x=1")).toBe(true);
        expect(isResourceUrl("/api/resources/res-1/file#hash")).toBe(true);
        expect(isResourceUrl("/api/resources/res-1/other")).toBe(false);
        expect(isResourceUrl(undefined)).toBe(false);
    });
});
