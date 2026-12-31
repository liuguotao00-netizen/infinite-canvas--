import { describe, expect, test, vi } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { buildGenerationLogConfig, normalizeLog } from "./image-history-builder";

vi.mock("@/shared/media/image-storage", () => ({
    resolveImageUrl: vi.fn(async (_storageKey?: string, fallback?: string) => fallback || ""),
    ensureImagePreview: vi.fn(async () => undefined),
}));

describe("P1-24 图片工作台历史构建与归一化保留扩展字段", () => {
    test("buildGenerationLogConfig 与 normalizeLog 完整保留 imageResolution / imageParameters / imageOutputFormat", async () => {
        const config = buildGenerationLogConfig({
            ...defaultConfig,
            model: "seedream-4.5",
            imageModel: "seedream-4.5",
            imageChannelId: "ch-1",
            activeChannelId: "ch-1",
            size: "16:9",
            quality: "high",
            count: "2",
            imageResolution: "2k",
            imageOutputFormat: "webp",
            imageParameters: { watermark: false, seed: 2026, style: "cinematic" },
        });

        expect(config.imageResolution).toBe("2k");
        expect(config.imageOutputFormat).toBe("webp");
        expect(config.imageParameters).toEqual({ watermark: false, seed: 2026, style: "cinematic" });

        const normalized = await normalizeLog({
            id: "log-1",
            prompt: "霓虹街景",
            model: "seedream-4.5",
            status: "成功",
            config,
            images: [{ id: "img-1", storageKey: "resource:r1", dataUrl: "https://cdn.example/1.webp", durationMs: 1200, width: 1024, height: 576, bytes: 12345 }],
        });

        expect(normalized.config.imageResolution).toBe("2k");
        expect(normalized.config.imageOutputFormat).toBe("webp");
        expect(normalized.config.imageParameters).toEqual({ watermark: false, seed: 2026, style: "cinematic" });
    });

    test("normalizeLog 兼容读取历史已序列化为 JSON 字符串的 imageParameters", async () => {
        const normalized = await normalizeLog({
            id: "log-legacy",
            prompt: "历史记录",
            model: "seedream-4.5",
            status: "失败",
            config: {
                model: "seedream-4.5",
                imageModel: "seedream-4.5",
                activeChannelId: "ch-1",
                imageChannelId: "ch-1",
                quality: "auto",
                size: "1:1",
                count: "1",
                imageResolution: "4k",
                imageOutputFormat: "png",
                imageParameters: JSON.stringify({ watermark: true, seed: 88 }) as unknown as Record<string, string>,
            },
        });

        expect(normalized.config.imageResolution).toBe("4k");
        expect(normalized.config.imageOutputFormat).toBe("png");
        expect(normalized.config.imageParameters).toEqual({ watermark: true, seed: 88 });
    });
});
