import { parseImageParameters } from "@/shared/lib/image-parameters";
import { preserveImageSettings, type ImageSettings } from "@/shared/lib/media-settings";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";

export function imageSettingsFromAiConfig(config: AiConfig): ImageSettings {
    const mergedExtensions = { ...(config.imageParameters || {}) };
    if (config.imageResolution) mergedExtensions.imageResolution = config.imageResolution;
    return {
        size: config.size,
        quality: config.quality,
        imageResolution: config.imageResolution || mergedExtensions.imageResolution,
        count: config.count,
        transparentBackground: mergedExtensions.transparentBackground,
        imageParameters: JSON.stringify(mergedExtensions),
    };
}

function applyImageSettingsToAiConfig(config: AiConfig, value: ImageSettings, transparentBackgroundSupported = false): AiConfig {
    const extensions = parseImageParameters(value.imageParameters);
    const imageParameters: Record<string, string> = {};
    for (const [key, raw] of Object.entries(extensions)) {
        if (imageHostKeys.has(key)) continue;
        imageParameters[key] = String(raw);
    }
    return {
        ...config,
        size: value.size || config.size,
        quality: value.quality || config.quality,
        imageResolution: value.imageResolution || "",
        count: value.count || config.count,
        imageParameters: {
            ...imageParameters,
            ...(transparentBackgroundSupported && value.transparentBackground ? { transparentBackground: value.transparentBackground } : {}),
        },
    };
}

const imageHostKeys = new Set(["size", "imageResolution", "quality", "count", "transparentBackground"]);

/** 硬切：按渠道模型能力合同归一化图片相关 AiConfig 字段（影策 preserve + 目录合同）。 */
export function withPreservedImageConfig(config: AiConfig): AiConfig {
    const model = config.imageModel || config.model;
    const profile = mergedImageCapabilityConfig(config, model);
    if (!profile) return config;
    const protocol = catalogModelProtocol(config, model, config.imageChannelId || config.activeChannelId);
    const preserved = preserveImageSettings(profile, imageSettingsFromAiConfig(config), protocol || undefined);
    return applyImageSettingsToAiConfig(config, preserved, profile.transparentBackground.supported);
}

export function preservedImageSettingsView(config: AiConfig) {
    const model = config.imageModel || config.model;
    const profile = mergedImageCapabilityConfig(config, model);
    if (!profile) return null;
    const protocol = catalogModelProtocol(config, model, config.imageChannelId || config.activeChannelId);
    return { profile, current: preserveImageSettings(profile, imageSettingsFromAiConfig(config), protocol || undefined) };
}