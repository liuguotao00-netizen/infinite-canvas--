import { expect, test } from "vitest";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { assessGenerationCapability, imageExecutionCapabilities } from "./model-capability-resolution";

const PLAIN = "plain-image";
const EDIT = "reference-edit";
const NATIVE = "native-layer";
const TEXT_VISION = "vision-text";
const TEXT_PLAIN = "plain-text";

function imageConfig(overrides: Record<string, unknown> = {}) {
    return {
        references: { promptMaxChars: 32000, maxImages: 4, maxImageBytes: 30 * 1024 * 1024, maskSupported: true },
        size: { parameter: "size", values: ["auto", "1:1", "1024x1024"], default: "1:1", allowCustom: true },
        resolution: { supported: false, values: [], default: "auto" },
        quality: { supported: true, values: ["auto", "high"], default: "auto" },
        transparentBackground: { supported: true, default: false },
        responseFormat: { supported: true, default: "auto" },
        outputFormat: { supported: true },
        maxOutputs: 1,
        ...overrides,
    };
}

function config(): AiConfig {
    const models = [PLAIN, EDIT, NATIVE, TEXT_VISION, TEXT_PLAIN];
    const costs = [
        { model: TEXT_VISION, capability: "text", protocol: "openai-response", capabilityConfig: { version: 1, text: { references: { maxImages: 1 } } } },
        { model: TEXT_PLAIN, capability: "text", protocol: "openai-response", capabilityConfig: { version: 1, text: { references: { maxImages: 0 } } } },
        { model: PLAIN, capability: "image", protocol: "openai-image", capabilityConfig: { version: 1, image: imageConfig({ references: { promptMaxChars: 32000, maxImages: 0, maskSupported: false }, transparentBackground: { supported: false, default: false } }) } },
        { model: EDIT, capability: "image", protocol: "openai-image", capabilityConfig: { version: 1, image: imageConfig({ transparentBackground: { supported: false, default: false } }) } },
        { model: NATIVE, capability: "image", protocol: "image-tools-layer-decomposition", capabilityConfig: { version: 1, image: imageConfig() } },
    ];
    return {
        ...defaultConfig,
        model: TEXT_VISION,
        textModel: TEXT_VISION,
        imageModel: EDIT,
        models,
        textModels: [TEXT_VISION, TEXT_PLAIN],
        imageModels: [PLAIN, EDIT, NATIVE],
        activeChannelId: "ch",
        textChannelId: "ch",
        imageChannelId: "ch",
        publicChannels: [{ id: "ch", name: "测试", enabled: true, models, modelCosts: costs }],
    } as AiConfig;
}

test("能力描述正确区分纯文生图、参考图编辑与原生拆层模型", () => {
    const cfg = config();
    expect(imageExecutionCapabilities(cfg, PLAIN)).toMatchObject({
        available: true,
        acceptsReferenceImages: false,
        supportsLayeredGeneration: false,
        supportsNativeLayerDecomposition: false,
        maxOutputs: 1,
    });
    expect(imageExecutionCapabilities(cfg, EDIT)).toMatchObject({
        available: true,
        acceptsReferenceImages: true,
        supportsLayeredGeneration: true,
        supportsTransparentOutput: false,
        supportsMask: true,
        maxReferenceImages: 4,
    });
    expect(imageExecutionCapabilities(cfg, NATIVE)).toMatchObject({
        supportsNativeLayerDecomposition: true,
        nativeDecompositionProtocol: "image-tools",
    });
    expect(imageExecutionCapabilities(cfg, "ghost").available).toBe(false);
});

test("普通参考图模型可用于逐层生成，纯文生图与缺透明处理给出准确原因", () => {
    const cfg = config();
    const negative = assessGenerationCapability(cfg, { model: PLAIN }, { mode: "image", imageCount: 1 });
    expect(negative.eligible).toBe(false);
    expect(negative.gaps.map((gap) => gap.code)).toContain("media-input-unsupported");

    const layered = assessGenerationCapability(cfg, { model: EDIT }, { mode: "image", imageCount: 1, strategy: "layered-layer-generation" });
    expect(layered).toMatchObject({ eligible: true, gaps: [], needsBackgroundRemovalPostProcess: false });

    const needsTransparent = assessGenerationCapability(cfg, { model: EDIT }, { mode: "image", imageCount: 1, strategy: "layered-layer-generation", requiresTransparentOutput: true });
    expect(needsTransparent.eligible).toBe(false);
    expect(needsTransparent.needsBackgroundRemovalPostProcess).toBe(true);
    expect(needsTransparent.gaps.map((gap) => gap.code)).toEqual(["transparent-output-unsupported"]);

    const withPostProcess = assessGenerationCapability(
        cfg,
        { model: EDIT },
        { mode: "image", imageCount: 1, strategy: "layered-layer-generation", requiresTransparentOutput: true, allowBackgroundRemovalPostProcess: true },
    );
    expect(withPostProcess).toMatchObject({ eligible: true, gaps: [], needsBackgroundRemovalPostProcess: true });

    const native = assessGenerationCapability(cfg, { model: NATIVE }, { mode: "image", imageCount: 1, strategy: "native-layer-decomposition", requiresTransparentOutput: true });
    expect(native.eligible).toBe(true);
    expect(assessGenerationCapability(cfg, { model: EDIT }, { mode: "image", imageCount: 1, strategy: "native-layer-decomposition" }).eligible).toBe(false);
});

test("参考数量、蒙版、文字识图和视频输入沿用同一能力约束", () => {
    const cfg = config();
    expect(assessGenerationCapability(cfg, { model: EDIT }, { mode: "image", imageCount: 5 }).gaps.map((gap) => gap.code)).toEqual(["image-capacity-exceeded"]);
    const noMask = assessGenerationCapability(cfg, { model: PLAIN }, { mode: "image", imageCount: 1, hasMask: true });
    expect(noMask.gaps.map((gap) => gap.code)).toContain("mask-unsupported");
    expect(assessGenerationCapability(cfg, { model: PLAIN }, { mode: "image", imageCount: 1, videoCount: 1 }).gaps.map((gap) => gap.code)).toContain("video-input-unsupported");
    expect(assessGenerationCapability(cfg, { model: TEXT_VISION }, { mode: "text", imageCount: 1 }).eligible).toBe(true);
    expect(assessGenerationCapability(cfg, { model: TEXT_VISION }, { mode: "text", imageCount: 2 }).gaps.map((gap) => gap.code)).toEqual(["image-capacity-exceeded"]);
    expect(assessGenerationCapability(cfg, { model: TEXT_PLAIN }, { mode: "text", imageCount: 1 }).gaps.map((gap) => gap.code)).toEqual(["media-input-unsupported"]);
    expect(assessGenerationCapability(cfg, { model: "" }, { mode: "image" }).gaps.map((gap) => gap.code)).toEqual(["missing-model"]);
});
