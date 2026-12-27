import { defaultConfig, type AiConfig, type CatalogModelCost } from "@/shared/lib/model-config-pure";
import type { ImageCapabilityConfig, ImageParameter } from "@/shared/types/image-capability";

export const VISION_TEXT_MODEL = "vision-text";
export const PLAIN_TEXT_MODEL = "plain-text";
export const LAYER_DEDICATED_MODEL = "layer-dedicated";
export const LAYER_SEEDREAM_MODEL = "layer-seedream";
export const PLAIN_IMAGE_MODEL = "plain-image";

function imageCapability(overrides: Partial<ImageCapabilityConfig> = {}): ImageCapabilityConfig {
    return {
        references: { promptMaxChars: 32000, maxImages: 4, maxImageBytes: 30 * 1024 * 1024, maskSupported: true },
        size: {
            parameter: "size",
            values: ["auto", "1:1", "4:3", "3:4", "16:9", "9:16", "1024x1024"],
            default: "1:1",
            allowCustom: true,
        },
        resolution: { supported: false, values: [], default: "auto" },
        quality: { supported: true, values: ["auto", "low", "medium", "high"], default: "auto" },
        transparentBackground: { supported: true, default: false },
        responseFormat: { supported: true, default: "auto" },
        outputFormat: { supported: true },
        maxOutputs: 1,
        ...overrides,
    };
}

const seedreamParameters: ImageParameter[] = [
    { name: "layerDecomposition", label: "图层拆分", type: "boolean", default: true, binding: "providerOptions.volcengine-ark-image.layer_decomposition" },
    { name: "maxImages", label: "最大图层", type: "integer", default: 10, min: 2, max: 10, binding: "providerOptions.volcengine-ark-image.max_images" },
    { name: "layerSize", label: "图层尺寸", type: "string", default: "auto", binding: "providerOptions.volcengine-ark-image.layer_size" },
    { name: "outputFormat", label: "输出格式", type: "string", default: "png", binding: "providerOptions.volcengine-ark-image.output_format" },
];

function modelCost(model: string, capability: "text" | "image", protocol: string, capabilityConfig: Record<string, unknown>): CatalogModelCost {
    return { model, capability, protocol, capabilityConfig, available: true };
}

/** 图内文字编辑与图层分解测试目录：覆盖文本识图、专用图层协议、Seedream 兼容与普通图片模型。 */
export function buildImageToolsConfig(overrides: Partial<AiConfig> = {}): AiConfig {
    const models = [VISION_TEXT_MODEL, PLAIN_TEXT_MODEL, LAYER_DEDICATED_MODEL, LAYER_SEEDREAM_MODEL, PLAIN_IMAGE_MODEL];
    const modelCosts = [
        modelCost(VISION_TEXT_MODEL, "text", "openai-response", { version: 1, text: { references: { maxImages: 1, promptMaxChars: 32000 } } }),
        modelCost(PLAIN_TEXT_MODEL, "text", "openai-response", { version: 1, text: { references: { maxImages: 0, promptMaxChars: 32000 } } }),
        modelCost(LAYER_DEDICATED_MODEL, "image", "image-tools-layer-decomposition", { version: 1, image: imageCapability() }),
        modelCost(LAYER_SEEDREAM_MODEL, "image", "volcengine-ark-image", {
            version: 1,
            image: imageCapability({ parameters: seedreamParameters }),
        }),
        modelCost(PLAIN_IMAGE_MODEL, "image", "openai-image", { version: 1, image: imageCapability() }),
    ];
    return {
        ...defaultConfig,
        model: VISION_TEXT_MODEL,
        textModel: VISION_TEXT_MODEL,
        imageModel: LAYER_DEDICATED_MODEL,
        models,
        textModels: [VISION_TEXT_MODEL, PLAIN_TEXT_MODEL],
        imageModels: [LAYER_DEDICATED_MODEL, LAYER_SEEDREAM_MODEL, PLAIN_IMAGE_MODEL],
        activeChannelId: "ch",
        textChannelId: "ch",
        imageChannelId: "ch",
        publicChannels: [
            {
                id: "ch",
                name: "测试渠道",
                enabled: true,
                models,
                modelCosts,
            },
        ],
        ...overrides,
    };
}
