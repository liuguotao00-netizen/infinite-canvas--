import { describe, expect, test } from "vitest";

import { canvasAgentToolPresentation, hasCanvasAgentToolPresentation } from "./agent-tool-meta";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "./image-config-preserve";
import { emptyAdminImageCapability } from "./image-capability-defaults";
import { imageParameterRequest, manifestImageParametersFromProtocol, parseImageParameters, resolveImageParameters } from "./image-parameters";
import { preserveImageSettings, resolvedMediaConfig } from "./media-settings";
import { parsePersistedAiConfig, serializePersistedAiConfig } from "./model-config-persist";
import { defaultConfig, type AiConfig } from "./model-config-pure";
import { applyModelSelection, modelRequestOptions } from "./model-selection";
import type { ImageCapabilityConfig } from "@/shared/types/image-capability";

const seedreamProfile: ImageCapabilityConfig = {
    parameters: [
        { name: "size", label: "尺寸", type: "string", values: ["1:1", "16:9"], default: "1:1", encoding: "ratio", pricing: true },
        { name: "imageResolution", label: "分辨率", type: "string", values: ["1k", "2k"], default: "2k", pricing: true },
        { name: "watermark", label: "水印", type: "boolean", default: false },
        { name: "seed", label: "随机种子", type: "integer", min: 0, max: 999999, default: 42 },
        { name: "guidanceScale", label: "引导系数", type: "number", min: 1, max: 10, step: 0.5, default: 3.5 },
        { name: "transparentBackground", label: "透明背景", type: "boolean", default: false, pricing: true },
    ],
    references: { promptMaxChars: 4000, maxImages: 4, maxImageBytes: 10 * 1024 * 1024, maskSupported: false },
    size: { parameter: "aspect_ratio", values: ["1:1", "16:9"], default: "1:1", allowCustom: false },
    resolution: { supported: true, values: ["1k", "2k"], default: "2k" },
    quality: { supported: false, values: [], default: "auto" },
    transparentBackground: { supported: true, default: false },
    responseFormat: { supported: false },
    outputFormat: { supported: true },
    maxOutputs: 4,
};

function configWithSeedream(overrides: Partial<AiConfig> = {}): AiConfig {
    return {
        ...defaultConfig,
        model: "seedream-4.5",
        imageModel: "seedream-4.5",
        imageChannelId: "ch-1",
        activeChannelId: "ch-1",
        publicChannels: [
            {
                id: "ch-1",
                name: "火山",
                models: ["seedream-4.5"],
                modelCosts: [
                    {
                        model: "seedream-4.5",
                        capability: "image",
                        protocol: "volcengine-image",
                        capabilityConfig: { version: 1, image: seedreamProfile },
                    },
                ],
            },
        ],
        ...overrides,
    };
}

describe("P0-10 强类型图片参数全链路（零 String 强转与零 JSON 乒乓）", () => {
    test("withPreservedImageConfig / preserveImageSettings / resolvedMediaConfig / imageParameterRequest 全链路保留 boolean 与 number 原生类型", () => {
        const cfg = configWithSeedream({
            size: "16:9",
            imageResolution: "2k",
            imageParameters: {
                watermark: false,
                seed: 12345,
                guidanceScale: 4.5,
                transparentBackground: true,
            },
        });

        const settings = imageSettingsFromAiConfig(cfg);
        expect(typeof settings.imageParameters).toBe("object");
        expect(settings.imageParameters).toMatchObject({ watermark: false, seed: 12345, guidanceScale: 4.5 });

        const preservedSettings = preserveImageSettings(seedreamProfile, settings, "volcengine-image");
        expect(preservedSettings.imageParameters).toEqual({
            watermark: false,
            seed: 12345,
            guidanceScale: 4.5,
        });

        const preservedConfig = withPreservedImageConfig(cfg);
        expect(preservedConfig.imageParameters).toEqual({
            watermark: false,
            seed: 12345,
            guidanceScale: 4.5,
            transparentBackground: true,
        });

        const resolved = resolvedMediaConfig(cfg, "image", "seedream-4.5");
        expect(resolved.imageParameters).toEqual({
            watermark: false,
            seed: 12345,
            guidanceScale: 4.5,
            transparentBackground: true,
        });

        // 严格校验模式绝不因 boolean/number 被强转为 string 而抛错
        const req = imageParameterRequest(
            seedreamProfile,
            {
                size: resolved.size,
                imageResolution: resolved.imageResolution,
                count: resolved.count,
                transparentBackground: resolved.imageParameters.transparentBackground as boolean,
                imageParameters: resolved.imageParameters,
            },
            true,
        );
        expect(req).toEqual({
            size: "16:9",
            imageResolution: "2k",
            watermark: false,
            seed: 12345,
            guidanceScale: 4.5,
            transparentBackground: true,
        });

        const options = modelRequestOptions(cfg, "image");
        expect(options.watermark).toBe(false);
        expect(options.seed).toBe(12345);
        expect(options.guidanceScale).toBe(4.5);
        expect(options.transparentBackground).toBe(true);
    });

    test("applyModelSelection 与持久化编解码保留原生 boolean/number 并兼容读取历史 JSON 字符串", () => {
        const cfg = configWithSeedream({
            imageParameters: { watermark: true, seed: 777, guidanceScale: 5 },
        });
        const patch = applyModelSelection(cfg, "seedream-4.5", "ch-1", "image");
        expect(patch.imageParameters).toEqual({ watermark: true, seed: 777, guidanceScale: 5 });

        const serialized = serializePersistedAiConfig(cfg);
        expect(serialized.imageParameters).toEqual({ watermark: true, seed: 777, guidanceScale: 5 });

        const restoredFromObject = parsePersistedAiConfig({ state: { config: serialized } });
        expect(restoredFromObject.imageParameters).toEqual({ watermark: true, seed: 777, guidanceScale: 5 });

        const restoredFromLegacyJson = parsePersistedAiConfig({
            state: {
                config: {
                    imageParameters: JSON.stringify({ watermark: false, seed: 99, style: "anime" }),
                },
            },
        });
        expect(restoredFromLegacyJson.imageParameters).toEqual({ watermark: false, seed: 99, style: "anime" });
        expect(parseImageParameters(JSON.stringify({ watermark: false, seed: 99 }))).toEqual({ watermark: false, seed: 99 });
    });
});

describe("P2-9 agent-tool-meta knowledge_search 元数据", () => {
    test("提供 knowledge_search 的中文只读元数据", () => {
        expect(hasCanvasAgentToolPresentation("knowledge_search")).toBe(true);
        const meta = canvasAgentToolPresentation("knowledge_search");
        expect(meta.category).toBe("read");
        expect(meta.title).toContain("知识库");
        expect(meta.runningLabel).toContain("知识库");
    });
});

describe("协议声明图片参数与宿主画幅×分辨率矩阵正交契约", () => {
    test("dashscope-qwen-image 等像素型协议保留 encoding/default/values 并生成完整 1K/2K/4K 尺寸矩阵", () => {
        const defs = manifestImageParametersFromProtocol([
            {
                name: "size",
                label: "画幅 / 尺寸",
                type: "string",
                binding: "aspectRatio",
                encoding: "pixels",
                values: ["auto", "1024x1024", "1536x864", "864x1536", "2048x2048", "2560x1440", "1440x2560", "4096x4096", "3840x2160", "2160x3840"],
                default: "1024x1024",
                pricing: true,
            },
            {
                name: "imageResolution",
                label: "分辨率",
                type: "string",
                binding: "resolution",
                values: ["1k", "2k", "4k"],
                default: "1k",
                pricing: true,
            },
            {
                name: "count",
                label: "生成数量",
                type: "integer",
                binding: "imageCount",
                min: 1,
                max: 6,
                step: 1,
                default: 1,
            },
            {
                name: "promptExtend",
                label: "智能扩写提示词",
                type: "boolean",
                binding: "providerOptions.dashscope-qwen-image.prompt_extend",
                default: true,
                enabled: true,
            },
        ]);

        expect(defs[0].encoding).toBe("pixels");
        expect(defs[0].default).toBe("1024x1024");
        expect(defs[2].max).toBe(6);

        const resolved = resolveImageParameters(emptyAdminImageCapability(), defs, "qwen-image-3.0", "dashscope-qwen-image");
        expect(resolved.size.parameter).toBe("size");
        expect(resolved.resolution.supported).toBe(true);
        expect(resolved.resolution.values).toEqual(["1k", "2k", "4k"]);
        expect(resolved.size.presets?.some((p) => p.tier === "1k" && p.ratio === "16:9" && p.size === "1536x864")).toBe(true);
        expect(resolved.size.presets?.some((p) => p.tier === "2k" && p.ratio === "1:1" && p.size === "2048x2048")).toBe(true);
        expect(resolved.size.presets?.some((p) => p.tier === "4k" && p.ratio === "16:9" && p.size === "3840x2160")).toBe(true);
    });
});
