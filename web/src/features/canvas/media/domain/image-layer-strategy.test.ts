import { expect, test } from "vitest";
import {
    experimentalLayerPrompt,
    imageLayerBackgroundPatch,
    imageLayerExtractionTargets,
    imageLayerGenerationConfig,
    imageLayerModelCalls,
    imageLayerProviderMetadata,
    imageLayerRemovalPrompt,
    IMAGE_LAYER_REGION_INSTRUCTIONS,
    LAYER_DECOMPOSITION_PROTOCOL,
    layerDecompositionConfig,
    layerDecompositionProtocol,
    parseImageLayerGeneration,
    resolveImageLayerExtractions,
    supportsLayerDecomposition,
    supportsImageLayerDecompositionModel,
    supportsImageLayerLayeredModel,
    supportsImageLayerExecutionModel,
    imageLayerModelStrategy,
    imageLayerLayeredGenerationConfig,
    imageLayerLayeredGenerationError,
    supportsSeedreamLayerDecomposition,
    validateImageLayerRegion,
    type ImageLayerBackgroundPatch,
    type ImageLayerExtraction,
    type ImageLayerSource,
    type LayerDecompositionProtocol,
} from "./image-layer-strategy";
import { buildImageToolsConfig, LAYER_DEDICATED_MODEL, LAYER_SEEDREAM_MODEL, PLAIN_IMAGE_MODEL } from "./image-tools-test-fixture";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";

test("区域校验限制坐标范围、最小尺寸、形状与圆角比例", () => {
    expect(validateImageLayerRegion({ bbox: [10, 20, 500, 600], shape: "rect" })).toEqual({ bbox: [10, 20, 500, 600], shape: "rect" });
    expect(validateImageLayerRegion({ bbox: [0, 0, 100, 100], shape: "rounded-rect", radiusRatio: 0.2 })).toEqual({
        bbox: [0, 0, 100, 100],
        shape: "rounded-rect",
        radiusRatio: 0.2,
    });
    expect(() => validateImageLayerRegion({ bbox: [0, 0, 1, 100], shape: "rect" })).toThrow("原图提取区域无效");
    expect(() => validateImageLayerRegion({ bbox: [0, 0, 100, 100], shape: "ellipse" as const, radiusRatio: 0.1 })).not.toThrow();
    expect(() => validateImageLayerRegion({ bbox: [0, 0, 100, 100], shape: "star" as never })).toThrow("形状无效");
    expect(() => validateImageLayerRegion({ bbox: [0, 0, 100, 100], shape: "rounded-rect", radiusRatio: 0.8 })).toThrow("圆角比例");
    expect(() => validateImageLayerRegion({ bbox: [-1, 0, 100, 100], shape: "rect" })).toThrow("原图提取区域无效");
});

test("提取策略按图层角色解析并拒绝无效或不一致的组合", () => {
    expect(resolveImageLayerExtractions(2)).toEqual([{ method: "generate" }, { method: "generate" }]);
    expect(resolveImageLayerExtractions(2, [{ method: "generate" }, { method: "source-region", region: { bbox: [0, 0, 100, 100], shape: "rect" } }], [false, true])).toEqual([
        { method: "generate" },
        { method: "source-region", region: { bbox: [0, 0, 100, 100], shape: "rect" } },
    ]);
    expect(resolveImageLayerExtractions(2, [{ method: "source" }, { method: "generate" }], [false, false])).toEqual([{ method: "source" }, { method: "generate" }]);
    expect(() => resolveImageLayerExtractions(2, [{ method: "source" }, { method: "generate" }], [false, true])).toThrow("不能同时移除");
    expect(() => resolveImageLayerExtractions(2, [{ method: "source-region", region: { bbox: [0, 0, 100, 100], shape: "rect" } }, { method: "generate" }])).toThrow("第 1 层");
    expect(() => resolveImageLayerExtractions(2, [{ method: "generate" }, { method: "source-region" }])).toThrow("第 2 层");
    expect(() => resolveImageLayerExtractions(2, [{ method: "generate" }])).toThrow("数量");
    expect(() => resolveImageLayerExtractions(9)).toThrow("数量");
    expect(imageLayerExtractionTargets(["背景", "主体，区域 <bbox>1 2 3 4</bbox>"], [{ method: "generate" }, { method: "source-region", region: { bbox: [10, 20, 300, 400], shape: "rect" } }])).toEqual([
        "背景",
        "主体，区域 <bbox>10 20 300 400</bbox>",
    ]);
});

test("底图局部修补只覆盖明确移除对象的区域，模型调用数按提取方式计算", () => {
    const source: ImageLayerSource = { dataUrl: "data:image/png;base64,AA", storageKey: "resource:a" };
    const extractions: ImageLayerExtraction[] = [{ method: "generate" }, { method: "source-region", region: { bbox: [10, 10, 200, 200], shape: "rect" } }];
    const patch: ImageLayerBackgroundPatch | undefined = imageLayerBackgroundPatch(source, extractions, [false, true]);
    expect(patch?.regions).toHaveLength(1);
    expect(imageLayerBackgroundPatch(source, extractions, [false, false])).toBeUndefined();
    expect(imageLayerBackgroundPatch(source, [{ method: "source" }, extractions[1]], [false, true])).toBeUndefined();
    expect(imageLayerBackgroundPatch(source, [extractions[0], { method: "generate" }], [false, true])).toBeUndefined();
    expect(imageLayerModelCalls(extractions, true)).toBe(1);
    expect(imageLayerModelCalls(extractions, false)).toBe(1);
    expect(imageLayerModelCalls([extractions[0], { method: "generate" }], true)).toBe(3);
    expect(imageLayerModelCalls([extractions[0], { method: "generate" }], false)).toBe(2);
    expect(imageLayerModelCalls([{ method: "source" }, { method: "source-region", region: extractions[1].region! }], true)).toBe(0);
});

test("独立生成参数严格校验提示词、角色透明度与额外字段", () => {
    expect(parseImageLayerGeneration({ prompt: " 移除对象并补全背景 ", background: "opaque" }, 0)).toEqual({ prompt: "移除对象并补全背景", background: "opaque" });
    expect(parseImageLayerGeneration({ prompt: "主体", background: "transparent" }, 1)).toEqual({ prompt: "主体", background: "transparent" });
    for (const [value, index] of [
        [undefined, 0],
        [{}, 0],
        [{ prompt: " ", background: "opaque" }, 0],
        [{ prompt: "x".repeat(2401), background: "opaque" }, 0],
        [{ prompt: "主体", background: "opaque" }, 1],
        [{ prompt: "主体", background: "transparent", model: "other" }, 1],
        [{ prompt: "主体", background: "transparent", size: "1:1" }, 1],
    ] as const) {
        expect(() => parseImageLayerGeneration(value, index)).toThrow("未提交拆图任务");
    }
    expect(() => parseImageLayerGeneration({ prompt: "背景", background: "transparent" }, 0)).toThrow("图层角色冲突");
    const config = buildImageToolsConfig();
    expect(imageLayerGenerationConfig({ ...config, count: "4", size: "16:9", quality: "medium" }, { prompt: "背景", background: "opaque" }, 0)).toMatchObject({
        count: "1",
        size: "16:9",
        quality: "medium",
        transparentBackground: "false",
    });
    expect(imageLayerGenerationConfig(config, { prompt: "主体", background: "transparent" }, 1).transparentBackground).toBe("true");
});

test("单层提示词只包含本层契约并附带区域坐标说明", () => {
    const background = experimentalLayerPrompt({ prompt: "移除猫并补全背景", background: "opaque" });
    const foreground = experimentalLayerPrompt({ prompt: "保留主体", background: "transparent" }, [10, 20, 300, 400]);
    expect(background).toContain("alpha=255");
    expect(background).toContain("移除猫并补全背景");
    expect(background).not.toContain("alpha=0");
    expect(background).toContain(IMAGE_LAYER_REGION_INSTRUCTIONS);
    expect(foreground).toContain("alpha=0");
    expect(foreground).toContain("<bbox>10 20 300 400</bbox>");
    expect(foreground).not.toContain("alpha=255");
    const removal = imageLayerRemovalPrompt("主体");
    expect(removal).toContain("目标为：主体");
    expect(removal).toContain("alpha=0");
    const config = buildImageToolsConfig({ model: PLAIN_IMAGE_MODEL, imageModel: PLAIN_IMAGE_MODEL });
    expect(imageLayerProviderMetadata(config, 0)).toEqual({ providerOptions: { "openai-image": { background: "opaque" } } });
    expect(imageLayerProviderMetadata(config, 1)).toEqual({ providerOptions: { "openai-image": { background: "transparent" } } });
    expect(imageLayerProviderMetadata(buildImageToolsConfig(), 0)).toEqual({});
});

test("专用 image-tools 协议与 Seedream 能力必须由协议/模型能力声明，不能按名称猜测", () => {
    const config = buildImageToolsConfig();
    const dedicated: LayerDecompositionProtocol = layerDecompositionProtocol(config, LAYER_DEDICATED_MODEL);
    expect(dedicated).toBe("image-tools");
    expect(LAYER_DECOMPOSITION_PROTOCOL).toBe("image-tools-layer-decomposition");
    expect(supportsLayerDecomposition(config, LAYER_DEDICATED_MODEL)).toBe(true);
    expect(supportsSeedreamLayerDecomposition(config, LAYER_DEDICATED_MODEL)).toBe(false);
    expect(layerDecompositionProtocol(config, LAYER_SEEDREAM_MODEL)).toBe("seedream");
    expect(supportsSeedreamLayerDecomposition(config, LAYER_SEEDREAM_MODEL)).toBe(true);
    expect(supportsImageLayerDecompositionModel(config, LAYER_SEEDREAM_MODEL)).toBe(true);
    expect(supportsImageLayerDecompositionModel(config, PLAIN_IMAGE_MODEL)).toBe(false);
    expect(supportsLayerDecomposition(config, "bytedance/seedream-v5.5/layer-decomposition")).toBe(false);
    const disabledSeedream: AiConfig = {
        ...config,
        imageModel: "disabled-seedream",
        publicChannels: [
            {
                ...config.publicChannels[0],
                models: ["disabled-seedream"],
                modelCosts: [
                    {
                        model: "disabled-seedream",
                        capability: "image",
                        protocol: "volcengine-ark-image",
                        capabilityConfig: {
                            version: 1,
                            image: {
                                parameters: [{ name: "layerDecomposition", label: "图层拆分", type: "boolean", default: false }],
                            },
                        },
                    },
                ],
            },
        ],
    };
    expect(layerDecompositionProtocol(disabledSeedream, "disabled-seedream")).toBe("");
});

test("图层拆分配置固定单任务、解析渠道并按声明开启 Seedream 拆层参数", () => {
    const config = buildImageToolsConfig();
    const dedicated = layerDecompositionConfig(config, LAYER_DEDICATED_MODEL, { size: "1:1", quality: "high" });
    expect(dedicated).toMatchObject({ model: LAYER_DEDICATED_MODEL, imageModel: LAYER_DEDICATED_MODEL, count: "1", imageChannelId: "ch", activeChannelId: "ch", size: "1:1", quality: "high" });
    const seedream = layerDecompositionConfig(config, LAYER_SEEDREAM_MODEL, { size: "auto", maxImages: 4 });
    const parameters = seedream.imageParameters as unknown as Record<string, unknown>;
    expect(seedream).toMatchObject({ model: LAYER_SEEDREAM_MODEL, imageModel: LAYER_SEEDREAM_MODEL, count: "1" });
    expect(parameters).toMatchObject({ layerDecomposition: true, maxImages: 4, layerSize: "auto", outputFormat: "png" });
    expect(() => layerDecompositionConfig(config, PLAIN_IMAGE_MODEL)).toThrow("支持图层拆分");
    expect(() => layerDecompositionConfig(defaultConfig, LAYER_DEDICATED_MODEL)).toThrow("支持图层拆分");
});


test("普通参考图编辑模型可走逐层拆分策略；逐层配置不添加原生拆层参数，透明输出能力单独校验", () => {
    const config = buildImageToolsConfig();
    expect(imageLayerModelStrategy(config, LAYER_DEDICATED_MODEL)).toBe("native");
    expect(imageLayerModelStrategy(config, LAYER_SEEDREAM_MODEL)).toBe("native");
    expect(imageLayerModelStrategy(config, PLAIN_IMAGE_MODEL)).toBe("layered");
    expect(imageLayerModelStrategy(config, "unknown-model")).toBe("");
    expect(supportsImageLayerLayeredModel(config, PLAIN_IMAGE_MODEL)).toBe(true);
    expect(supportsImageLayerLayeredModel(config, LAYER_DEDICATED_MODEL)).toBe(false);
    expect(supportsImageLayerExecutionModel(config, PLAIN_IMAGE_MODEL)).toBe(true);
    expect(supportsImageLayerExecutionModel(config, "unknown-model")).toBe(false);

    const layered = imageLayerLayeredGenerationConfig(config, PLAIN_IMAGE_MODEL, { size: "1024x1024", quality: "high" });
    expect(layered).toMatchObject({ model: PLAIN_IMAGE_MODEL, imageModel: PLAIN_IMAGE_MODEL, count: "1", imageChannelId: "ch", size: "1024x1024", quality: "high" });
    expect(layered.imageParameters).toBe(config.imageParameters);
    expect(() => imageLayerLayeredGenerationConfig(config, "unknown-model")).toThrow("不能接收参考图片");

    expect(imageLayerLayeredGenerationError(config, PLAIN_IMAGE_MODEL, undefined, { requiresTransparentOutput: true })).toBe("");

    const noTransparent = {
        ...config,
        publicChannels: [{
            ...config.publicChannels[0],
            modelCosts: config.publicChannels[0].modelCosts!.map((cost) => cost.model === PLAIN_IMAGE_MODEL
                ? { ...cost, capabilityConfig: { ...cost.capabilityConfig, image: { ...(cost.capabilityConfig as { image: Record<string, unknown> }).image, transparentBackground: { supported: false, default: false } } } }
                : cost),
        }],
    };
    expect(imageLayerLayeredGenerationError(noTransparent, PLAIN_IMAGE_MODEL, undefined, { requiresTransparentOutput: true })).toContain("透明");
    expect(imageLayerLayeredGenerationError(noTransparent, PLAIN_IMAGE_MODEL, undefined, { requiresTransparentOutput: false })).toBe("");
});
