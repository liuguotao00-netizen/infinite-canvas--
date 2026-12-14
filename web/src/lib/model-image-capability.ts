import type { AdminImageCapabilityConfig } from "@/lib/admin-image-capability";
import { imageCapabilityFromRecord } from "@/lib/admin-image-capability-bridge";
import { catalogCapabilityConfigForModel } from "@/lib/catalog-capability";
import { imageParameterDefaults, imageParameterRequest, normalizeImageParameters } from "@/lib/image-parameters";
import type { ImageResolutionTier } from "@/lib/image-resolution-tiers";
import type { AiConfig } from "@/stores/use-config-store";

export type CatalogImageProfile = AdminImageCapabilityConfig;

export function catalogImageProfile(config: AiConfig, model: string, channelId?: string): CatalogImageProfile | null {
    const capability = catalogCapabilityConfigForModel(config, model, channelId || config.imageChannelId);
    if (!capability?.image || typeof capability.image !== "object") return null;
    return imageCapabilityFromRecord({ version: capability.version ?? 1, image: capability.image });
}

export function normalizeImageSizeSetting(profile: CatalogImageProfile, value?: string) {
    if (profile.size.parameter === "none") return "auto";
    const candidate = value?.trim() || profile.size.default;
    if (profile.size.allowCustom || profile.size.values.includes(candidate)) return candidate;
    return profile.size.default || profile.size.values[0] || "auto";
}

export function imageSizeRequest(profile: CatalogImageProfile, value?: string) {
    const parameter = profile.size.parameter;
    if (parameter === "none") return undefined;
    const normalized = normalizeImageSizeSetting(profile, value);
    if (!normalized || normalized === "auto") return undefined;
    return { parameter, value: normalized };
}

function imagePresetTierForSelection(profile: CatalogImageProfile, size: string): ImageResolutionTier | undefined {
    if (profile.size.parameter !== "aspect_ratio" || !size || size === "auto") return undefined;
    return profile.size.presets?.find((preset) => preset.ratio === size)?.tier as ImageResolutionTier | undefined;
}

/** 影策 normalizeImageValue：有 parameters 走参数合同，否则走 size/quality/resolution 合同。 */
export function normalizeImageValue(
    profile: CatalogImageProfile,
    value: {
        size?: string;
        quality?: string;
        imageResolution?: string;
        imageParameters?: string;
        count?: string;
        transparentBackground?: string;
    },
    protocol?: string,
) {
    if (profile.parameters?.length) {
        const values = imageParameterRequest(profile, value) || {};
        return {
            size: String(values.size ?? ""),
            quality: String(values.quality ?? ""),
            imageResolution: String(values.imageResolution ?? ""),
            count: String(values.count ?? 1),
            transparentBackground: String(values.transparentBackground ?? false),
            imageParameters: JSON.stringify(normalizeImageParameters(profile.parameters, value.imageParameters)),
        };
    }
    const size = normalizeImageSizeSetting(profile, value.size);
    const requestedQuality = String(value.quality || "")
        .trim()
        .toLowerCase();
    const presetTier = !profile.quality.supported && !profile.resolution.supported ? imagePresetTierForSelection(profile, size) : undefined;
    const quality = profile.quality.supported
        ? requestedQuality === "auto" || requestedQuality === "any"
            ? "auto"
            : value.quality && profile.quality.values.includes(value.quality)
              ? value.quality
              : profile.quality.default || "auto"
        : profile.resolution.supported
          ? profile.quality.default || "auto"
          : requestedQuality === "1k" || requestedQuality === "2k" || requestedQuality === "4k"
            ? requestedQuality
            : presetTier || profile.quality.default || "auto";
    const count = String(Math.max(1, Math.min(profile.maxOutputs, Math.floor(Math.abs(Number(value.count)) || 1))));
    const transparentBackground = profile.transparentBackground.supported && value.transparentBackground === "true" ? "true" : "false";
    const requestedResolution = String(value.imageResolution || "")
        .trim()
        .toLowerCase();
    const configuredResolution = profile.resolution.values.find((item) => item.trim().toLowerCase() === requestedResolution);
    const legacyResolutionProtocols = protocol === "grok-image" || protocol === "agnes-image";
    const legacyResolution = legacyResolutionProtocols && !profile.quality.supported ? profile.resolution.values.find((item) => item.trim().toLowerCase() === requestedQuality) : undefined;
    const imageResolution = profile.resolution.supported ? configuredResolution || legacyResolution || profile.resolution.default || "auto" : "auto";
    return {
        size,
        quality,
        ...(profile.resolution.supported ? { imageResolution } : {}),
        count,
        transparentBackground,
        imageParameters: "{}",
    };
}

export function defaultImageParamsForModel(config: AiConfig, model: string, channelId?: string): Partial<AiConfig> {
    const profile = catalogImageProfile(config, model, channelId || config.imageChannelId);
    if (!profile) return {};
    if (profile.parameters?.length) {
        const defaults = imageParameterDefaults(profile.parameters);
        const imageParameters: Record<string, string> = {};
        for (const [key, raw] of Object.entries(defaults)) imageParameters[key] = String(raw);
        return {
            size: String(defaults.size ?? profile.size.default ?? "auto"),
            quality: String(defaults.quality ?? profile.quality.default ?? "auto"),
            imageResolution: profile.resolution.supported ? String(defaults.imageResolution ?? profile.resolution.default ?? "auto") : "",
            count: String(defaults.count ?? 1),
            imageParameters,
        };
    }
    const sizeValues = profile.size.values.filter((value) => value !== "*");
    const sizeDefault = profile.size.default && profile.size.default !== "*" ? profile.size.default : sizeValues[0] || "1:1";
    return {
        size: sizeDefault,
        imageResolution: profile.resolution.supported ? profile.resolution.default || "auto" : "",
        quality: profile.quality.default || "auto",
        imageParameters: {},
        count: "1",
    };
}