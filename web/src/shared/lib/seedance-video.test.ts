import { describe, expect, test } from "vitest";

import { seedancePixelLabel } from "./seedance-video";

describe("seedancePixelLabel 规范分辨率映射与旧别名清零", () => {
    test("精确保留 480p / 720p / 1080p / 2k / 4k 像素映射", () => {
        expect(seedancePixelLabel("480p", "16:9")).toBe("864x496");
        expect(seedancePixelLabel("720p", "16:9")).toBe("1280x720");
        expect(seedancePixelLabel("1080P", "16:9")).toBe("1920x1080");
        expect(seedancePixelLabel("2K", "9:16")).toBe("1440x2560");
        expect(seedancePixelLabel("4k", "16:9")).toBe("3840x2160");
        expect(seedancePixelLabel("4K", "adaptive")).toBe("自动匹配");
    });

    test("不再将旧别名 low/medium/high 或未知高分辨率静默回落为 480p/720p", () => {
        expect(seedancePixelLabel("low", "16:9")).toBe("");
        expect(seedancePixelLabel("medium", "16:9")).toBe("");
        expect(seedancePixelLabel("high", "16:9")).toBe("");
        expect(seedancePixelLabel("8k", "16:9")).toBe("");
        expect(seedancePixelLabel("2160p", "16:9")).toBe("");
    });
});
