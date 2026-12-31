import type { ImageCapabilityConfig, ImageParameterValue } from "@/shared/types/image-capability";
import { imageCapabilityFromRecord } from "@/shared/lib/image-capability-bridge";
import { catalogCapabilityConfigForModel } from "@/shared/lib/catalog-capability";
import { imageParameterRequest, normalizeImageParameters } from "@/shared/lib/image-parameters";
import { catalogModelCostFor, selectableModelsByCapability, type AiConfig } from "@/shared/lib/model-config-pure";

export type CatalogImageProfile = ImageCapabilityConfig;

export function catalogImageProfile(config: AiConfig, model: string, channelId?: string): CatalogImageProfile | null {
    const capability = catalogCapabilityConfigForModel(config, model, channelId || config.imageChannelId);
    if (!capability?.image || typeof capability.image !== "object") return null;
    return imageCapabilityFromRecord({ version: capability.version ?? 1, image: capability.image });
}

/**
 * 全仓唯一透明去背景模型选择器：
 * 严格要求模型可用（cost.available !== false）、支持参考图输入（maxImages > 0）且支持透明背景输出；
 * 无符合条件的模型时返回空字符串，由调用方决定是否回退默认图片模型。
 */
export function selectTransparentBackgroundRemovalModel(config: AiConfig, excludeModel?: string): string {
    const exclude = excludeModel?.trim() || "";
    const candidates = selectableModelsByCapability(config, "image").filter((model) => {
        if (model === exclude) return false;
        const cost = catalogModelCostFor(config, model, config.imageChannelId);
        if (!cost || cost.available === false) return false;
        const profile = catalogImageProfile(config, model, config.imageChannelId);
        return Boolean(
            profile &&
                Number(profile.references.maxImages || 0) > 0 &&
                profile.transparentBackground.supported === true,
        );
    });
    return candidates[0] || "";
}

function normalizeImageSizeSetting(profile: CatalogImageProfile, value?: string) {
    if (profile.size.parameter === "none") return "auto";
    const candidate = value?.trim() || profile.size.default;
    if (profile.size.allowCustom || profile.size.values.includes(candidate)) return candidate;
    return profile.size.default || profile.size.values[0] || "auto";
}



/** normalizeImageValue：有 parameters 走参数合同，否则走 size/quality/resolution 合同，直接返回强类型 imageParameters 字典。 */
export function normalizeImageValue(
    profile: CatalogImageProfile,
    value: {
        size?: string;
        quality?: string;
        imageResolution?: string;
        imageParameters?: Record<string, ImageParameterValue> | string;
        count?: string;
        transparentBackground?: string;
    },
    _protocol?: string,
) {
    if (profile.parameters?.length) {
        const values = imageParameterRequest(profile, value) || {};
        return {
            size: String(values.size ?? ""),
            quality: String(values.quality ?? ""),
            imageResolution: String(values.imageResolution ?? ""),
            count: String(values.count ?? 1),
            transparentBackground: String(values.transparentBackground ?? false),
            imageParameters: normalizeImageParameters(profile.parameters, value.imageParameters),
        };
    }
    const size = normalizeImageSizeSetting(profile, value.size);
    const requestedQuality = String(value.quality || "")
        .trim()
        .toLowerCase();
    const quality = profile.quality.supported
        ? requestedQuality === "auto" || requestedQuality === "any"
            ? "auto"
            : value.quality && profile.quality.values.includes(value.quality)
              ? value.quality
              : profile.quality.default || "auto"
        : profile.quality.default || "auto";
    const count = String(Math.max(1, Math.min(profile.maxOutputs, Math.floor(Math.abs(Number(value.count)) || 1))));
    const transparentBackground = profile.transparentBackground.supported && value.transparentBackground === "true" ? "true" : "false";
    const requestedResolution = String(value.imageResolution || "")
        .trim()
        .toLowerCase();
    const configuredResolution = profile.resolution.values.find((item) => item.trim().toLowerCase() === requestedResolution);
    const imageResolution = profile.resolution.supported ? configuredResolution || profile.resolution.default || "auto" : "auto";
    return {
        size,
        quality,
        ...(profile.resolution.supported ? { imageResolution } : {}),
        count,
        transparentBackground,
        imageParameters: {} as Record<string, ImageParameterValue>,
    };
}