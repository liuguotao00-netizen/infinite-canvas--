import { describe, expect, test } from "vitest";

import { buildColorGradeBakeCacheKey } from "./color-grade-bake";

describe("color-grade-bake 缓存键", () => {
    test("暖调 sepia 变化时必须生成不同缓存键，禁止误命中旧缓存", () => {
        const base = {
            sourceUrl: "/api/resources/r1/file",
            grade: { brightness: 1, contrast: 1, saturate: 1, hueRotate: 0, sepia: 0 },
        };
        const warm = {
            ...base,
            grade: { ...base.grade, sepia: 0.45 },
        };
        expect(buildColorGradeBakeCacheKey(base)).not.toBe(buildColorGradeBakeCacheKey(warm));
        expect(buildColorGradeBakeCacheKey(warm)).toContain("|0.45");
    });

    test("不同账号 userScope 必须生成不同缓存键，禁止跨账号复用烘焙结果", () => {
        const meta = {
            sourceUrl: "/api/resources/r1/file",
            grade: { brightness: 110, contrast: 105, saturate: 100, hueRotate: 0, sepia: 0 },
        };
        const userAKey = buildColorGradeBakeCacheKey(meta, "user:alice");
        const userBKey = buildColorGradeBakeCacheKey(meta, "user:bob");
        expect(userAKey).not.toBe(userBKey);
        expect(userAKey.startsWith("user:alice|")).toBe(true);
        expect(userBKey.startsWith("user:bob|")).toBe(true);
    });
});
