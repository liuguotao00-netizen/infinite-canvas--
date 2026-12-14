import { catalogVideoCapability, inferVideoOperation, resolveVideoOperation, videoProfileForOperation, videoSecondsAllowed } from "@/lib/catalog-capability";
import { imageParameterAccepts, imageParameterDefaults, imageParameterRequest, parseImageParameters } from "@/lib/image-parameters";
import { catalogImageProfile } from "@/lib/model-image-capability";
import { groupModelsByDisplayName, mergedImageCapabilityConfig } from "@/lib/model-image-selection";
import { preserveImageSettings, preserveVideoBoolean, preserveVideoSettings, resolvedMediaConfig } from "@/lib/media-settings";
import type { CapabilitySpec } from "@/services/api/logical-models";
import { catalogModelCostFor, catalogModelProtocol, selectableModelsByCapability, type AiConfig, type ModelCapability } from "@/stores/use-config-store";

export type { DisplayModelGroup } from "@/lib/model-image-selection";
export { groupModelsByDisplayName, mergedImageCapabilityConfig };

export type ModelInputSummary = {
    textCount: number;
    imageCount: number;
    referenceImageCount?: number;
    videoCount: number;
    audioCount: number;
    characterCount: number;
    videoDurationsMs?: number[];
};

export type ModelRequirements = {
    capability?: ModelCapability;
    input?: ModelInputSummary;
    videoOperation?: string;
    videoSeconds?: string;
    imageSize?: string;
    options?: Record<string, unknown>;
};

export type ModelReferenceLimits = {
    maxImages: number;
    maxVideos: number;
    maxAudios: number;
};

export type ModelGenerationDefaults = Pick<AiConfig, "size" | "imageResolution" | "quality" | "count" | "videoSeconds" | "vquality" | "videoGenerateAudio" | "videoWatermark"> & {
    imageParameters?: string;
    transparentBackground?: string;
};

export function audioReferenceCapacity(config: AiConfig, model: string) {
    const protocol = catalogModelProtocol(config, model, config.audioChannelId);
    return protocol === "doubao-streaming-tts" || protocol === "evolink-seed-audio" ? 3 : 0;
}

export function isDoubaoAudioModel(config: AiConfig, model: string) {
    if (!String(model || "").trim()) return false;
    if (catalogModelProtocol(config, model, config.audioChannelId) === "doubao-streaming-tts") return true;
    return model.toLowerCase().startsWith("seed-audio");
}

export function audioModelForConnection(config: AiConfig, explicit = "") {
    const selected = String(explicit || "").trim();
    if (selected) return selected;
    if (String(config.audioModel || "").trim()) return config.audioModel;
    return (config.audioModels || []).find((item) => audioReferenceCapacity(config, item) > 0 || isDoubaoAudioModel(config, item)) || "";
}

export function audioModelForConnectionInput(config: AiConfig, input: ModelInputSummary) {
    const preferred = audioModelForConnection(config);
    const requirements: ModelRequirements = { capability: "audio", input };
    if (preferred && !modelCompatibilityError(config, preferred, requirements)) return preferred;
    const candidates = config.audioModels?.length ? config.audioModels : selectableModelsByCapability(config, "audio");
    return candidates.find((model) => !modelCompatibilityError(config, model, requirements)) || preferred;
}

export function doubaoAudioInputError(input: ModelInputSummary) {
    if (input.videoCount > 0) return "音频生成不能连接参考视频";
    if (input.imageCount > 0 && input.audioCount > 0) return "参考图片和参考音频不能同时连接";
    if (input.imageCount > 1) return "最多连接 1 张参考图片";
    if (input.audioCount > 3) return "最多连接 3 段参考音频";
    return "";
}

function videoOperationLabel(operation: string) {
    if (operation === "text_to_video") return "文生视频";
    if (operation === "image_to_video") return "图生视频";
    if (operation === "audio_to_video") return "音频生视频";
    if (operation === "reference_to_video") return "全模态参考";
    if (operation === "extend") return "视频续写";
    if (operation === "enhance") return "画质增强";
    if (operation === "depth") return "深度估计";
    return "当前生成模式";
}

export function modelCompatibilityError(config: AiConfig, model: string, requirements?: ModelRequirements) {
    const capability = requirements?.capability;
    if (!capability) return "";
    const input = requirements?.input;
    const visualInputCount = input ? input.imageCount + input.characterCount : 0;
    const cost = catalogModelCostFor(config, model, capability === "video" ? config.videoChannelId : config.imageChannelId);
    if (capability === "video" && requirements.videoOperation) {
        const video = catalogVideoCapability(config, model, config.videoChannelId);
        const limit = video?.modeLimits?.[requirements.videoOperation];
        if (video && limit) {
            const profile = videoProfileForOperation(video, requirements.videoOperation);
            const maxImages = Number(profile?.references?.maxImages || 0);
            if (visualInputCount > maxImages) return `${videoOperationLabel(requirements.videoOperation)}最多支持 ${maxImages} 张图片`;
            const ratio = requirements.options?.size;
            if (typeof ratio === "string" && ratio && (limit.ratios || []).length && !(profile?.ratios || []).includes(ratio)) return `${videoOperationLabel(requirements.videoOperation)}不支持 ${ratio} 画幅`;
        }
    }
    const logicalSpecs = cost?.logicalCapabilityProfiles?.length ? cost.logicalCapabilityProfiles : cost?.logicalCapabilitySpec ? [cost.logicalCapabilitySpec] : [];
    if (logicalSpecs.length) {
        const publicOptionNames = cost?.logicalCapabilitySpec?.options || {};
        const logicalRequirements = {
            ...requirements,
            options: Object.fromEntries(Object.entries(requirements.options || {}).filter(([name]) => Boolean(publicOptionNames[name]))),
        };
        const errors = logicalSpecs.map((spec) => logicalModelCompatibilityError(spec, logicalRequirements, visualInputCount));
        return errors.some((error) => !error) ? "" : errors[0] || "当前输入不受支持";
    }

    if (capability === "image") {
        const image = catalogImageProfile(config, model, config.imageChannelId);
        if (!image) return "当前模型未配置图片能力";
        if (requirements.imageSize && !image.size.allowCustom && !image.size.values.includes(requirements.imageSize)) return "不支持当前尺寸";
        if (!input) return "";
        if (input.videoCount > 0) return "图片模型不支持参考视频";
        if (input.audioCount > 0) return "图片模型不支持参考音频";
        if (visualInputCount > image.references.maxImages) return `最多支持 ${image.references.maxImages} 张参考图`;
        return "";
    }

    if (capability === "video") {
        const profile = catalogVideoCapability(config, model, config.videoChannelId);
        if (!profile) return "当前模型未配置视频能力";
        if (requirements.videoSeconds && !videoSecondsAllowed(profile, Number(requirements.videoSeconds))) return "不支持当前视频时长";
        if (!input) return "";
        if (visualInputCount > Number(profile.references?.maxImages || 0)) return `最多支持 ${profile.references?.maxImages || 0} 张参考图`;
        if (input.videoCount > Number(profile.references?.maxVideos || 0)) return `最多支持 ${profile.references?.maxVideos || 0} 个参考视频`;
        if (input.audioCount > Number(profile.references?.maxAudios || 0)) return `最多支持 ${profile.references?.maxAudios || 0} 个参考音频`;
        const operation = resolveVideoOperation(input, requirements.videoOperation);
        if (operation !== "concat" && (profile.operations || []).length && !(profile.operations || []).includes(operation)) return `不支持${videoOperationLabel(operation)}`;
        return "";
    }

    if (!input) return "";
    if (capability === "text") {
        if (input.audioCount > 0) return "文本模型不支持参考音频";
        return "";
    }
    if (isDoubaoAudioModel(config, model)) return doubaoAudioInputError(input);
    if (input.imageCount > 0 || input.videoCount > 0) return "音频模型不能连接参考图片或参考视频";
    if (input.characterCount > 1) return "角色配音一次只能引用一个角色卡";
    const maxAudios = audioReferenceCapacity(config, model);
    if (input.audioCount > maxAudios) {
        return maxAudios > 0 ? `当前音频模型最多支持 ${maxAudios} 个参考音频` : "当前音频模型不支持参考音频";
    }
    return "";
}

function logicalModelCompatibilityError(spec: CapabilitySpec, requirements: ModelRequirements, visualInputCount: number) {
    if (requirements.capability && spec.capability !== requirements.capability) return "不支持当前生成类型";
    const input = requirements.input;
    const counts: Record<string, number> = {
        text: 0,
        image: visualInputCount,
        video: input?.videoCount || 0,
        audio: input?.audioCount || 0,
    };
    for (const [kind, count] of Object.entries(counts)) {
        const constraint = spec.inputs?.[kind];
        if (!constraint && count > 0) return `不支持${kind}输入`;
        if (constraint && (count < constraint.min || count > constraint.max)) return `${kind}输入需为 ${constraint.min}-${constraint.max} 个`;
    }
    const operation = requirements.capability === "video" && input ? resolveVideoOperation(input, requirements.videoOperation) : requirements.videoOperation;
    if (operation && spec.operations?.length && !spec.operations.includes(operation)) return "不支持当前生成模式";
    const options = {
        ...requirements.options,
        ...(requirements.capability === "video" && requirements.videoSeconds ? { videoSeconds: requirements.videoSeconds } : {}),
        ...(requirements.capability === "image" && requirements.imageSize ? { size: requirements.imageSize } : {}),
    };
    for (const [name, value] of Object.entries(options)) {
        if (value === undefined || value === null || value === "") continue;
        const field = (spec.imageParameters as Array<{ name?: string; label?: string }> | undefined)?.find((item) => item.name === name);
        if (field && name !== "size" && !imageParameterAccepts(field as never, value)) return `不支持当前${field.label || name}`;
        if ((name === "quality" || name === "imageResolution") && /^(auto|any)$/i.test(String(value).trim())) continue;
        const constraint = spec.options?.[name];
        if (!constraint || !logicalOptionMatches(name, constraint, value)) return logicalOptionError(name);
    }
    return "";
}

function logicalOptionMatches(name: string, constraint: { values?: unknown[]; min?: number; max?: number; step?: number }, value: unknown) {
    if (constraint.values?.length) {
        if (constraint.values.includes("*")) return true;
        const requested = normalizeLogicalOptionValue(name, value);
        return constraint.values.some((candidate) => normalizeLogicalOptionValue(name, candidate) === requested);
    }
    const numeric = Number(value);
    if (!Number.isFinite(numeric)) return false;
    if (constraint.min !== undefined && numeric < constraint.min) return false;
    if (constraint.max !== undefined && numeric > constraint.max) return false;
    if (constraint.step !== undefined && constraint.min !== undefined) return Math.abs((numeric - constraint.min) / constraint.step - Math.round((numeric - constraint.min) / constraint.step)) < 1e-9;
    return true;
}

function normalizeLogicalOptionValue(name: string, value: unknown) {
    const normalized = String(value).trim().toLowerCase();
    if (name !== "vquality" && name !== "resolution") return normalized;
    return normalized.replace(/^(\d+)p$/, "$1");
}

function logicalOptionError(name: string) {
    const label: Record<string, string> = {
        size: "尺寸",
        quality: "质量",
        transparentBackground: "透明背景",
        count: "输出数量",
        videoSeconds: "时长",
        vquality: "分辨率",
        videoGenerateAudio: "同步音频",
        videoWatermark: "水印设置",
        audioVoice: "音色",
        audioFormat: "音频格式",
        audioSpeed: "语速",
    };
    return `不支持当前${label[name] || name}`;
}

export function compatibleModelInGroup(config: AiConfig, models: string[], requirements?: ModelRequirements, preferred?: string) {
    const compatible = models.filter((model) => !modelCompatibilityError(config, model, requirements));
    if (!compatible.length) return "";
    if (compatible.length === 1) return compatible[0];
    if (preferred && compatible.includes(preferred)) return preferred;
    const priceOf = (model: string) => {
        const cost = catalogModelCostFor(config, model);
        const price = cost && typeof (cost as { unitPriceMicrocredits?: number }).unitPriceMicrocredits === "number" ? (cost as { unitPriceMicrocredits?: number }).unitPriceMicrocredits : Number.POSITIVE_INFINITY;
        return Number.isFinite(price) ? price! : Number.POSITIVE_INFINITY;
    };
    return compatible.sort((left, right) => priceOf(left) - priceOf(right))[0];
}

export function resolveCompatibleModel(config: AiConfig, selected: string, requirements?: ModelRequirements) {
    if (!requirements?.capability) return selected;
    if (selected && (requirements.capability === "image" || requirements.capability === "video")) return selected;
    const options = selectableModelsByCapability(config, requirements.capability);
    if (!options.length) return selected;
    const selectedGroup = groupModelsByDisplayName(config, options).find((group) => group.models.includes(selected));
    if (!selectedGroup) return selected;
    return compatibleModelInGroup(config, selectedGroup.models, requirements, selected);
}

export function defaultImageParamsForModel(config: AiConfig, model: string): Pick<AiConfig, "size" | "imageResolution" | "quality"> & { transparentBackground?: string; imageParameters?: string } {
    const image = catalogImageProfile(config, model, config.imageChannelId);
    if (!image) return { size: "1:1", imageResolution: "auto", quality: "auto", transparentBackground: "false" };
    const sizeValues = image.size.values.filter((value) => value !== "*");
    const sizeDefault = image.size.default !== "*" && image.size.default ? image.size.default : sizeValues[0] || "1:1";
    return {
        size: sizeDefault,
        imageParameters: JSON.stringify(imageParameterDefaults(image.parameters)),
        imageResolution: image.resolution.supported ? image.resolution.default || "auto" : "auto",
        quality: image.quality.default || "auto",
        transparentBackground: String(image.transparentBackground.default ?? false),
    };
}

export function resolveModelGenerationDefaults(
    config: AiConfig,
    model: string,
    capability: "image" | "video" | undefined,
    explicit: Partial<ModelGenerationDefaults> = {},
    fallback: Partial<ModelGenerationDefaults> = {},
): Partial<ModelGenerationDefaults> {
    if (!capability) return {};
    const cost = catalogModelCostFor(config, model, capability === "video" ? config.videoChannelId : config.imageChannelId);
    const hasModelCapabilityProfile = Boolean(cost?.capabilityConfig || cost?.logicalModelId || cost?.logicalCapabilitySpec);
    const source = (key: keyof ModelGenerationDefaults) => explicit[key] ?? (hasModelCapabilityProfile ? undefined : fallback[key]);
    const protocol = catalogModelProtocol(config, model, capability === "video" ? config.videoChannelId : config.imageChannelId) || undefined;

    if (capability === "image") {
        const image = catalogImageProfile(config, model, config.imageChannelId);
        if (!image) return {};
        const normalized = preserveImageSettings(
            image,
            {
                size: source("size"),
                imageResolution: source("imageResolution"),
                imageParameters: source("imageParameters"),
                quality: source("quality"),
                count: source("count"),
                transparentBackground: source("transparentBackground"),
            },
            protocol,
        );
        const requestedCount = source("count") ?? normalized.count;
        return {
            ...normalized,
            count: /^-?\d+$/.test(String(requestedCount || "")) ? String(Math.max(1, Number(requestedCount))) : requestedCount,
        };
    }

    if (capability === "video") {
        const video = catalogVideoCapability(config, model, config.videoChannelId);
        if (!video) return {};
        const normalized = preserveVideoSettings(
            video,
            {
                seconds: source("videoSeconds"),
                ratio: source("size"),
                resolution: source("vquality"),
            },
            protocol,
        );
        return {
            videoSeconds: normalized.seconds,
            size: normalized.ratio,
            vquality: normalized.resolution.replace(/p$/i, ""),
            videoGenerateAudio: preserveVideoBoolean(video.generateAudio?.supported, video.generateAudio?.default, source("videoGenerateAudio")),
            videoWatermark: preserveVideoBoolean(video.watermark?.supported, video.watermark?.default, source("videoWatermark")),
        };
    }
    return {};
}

export function applyModelSelection(config: AiConfig, model: string, channelId: string | undefined, capability: "image" | "video"): Partial<AiConfig> {
    const next: AiConfig = {
        ...config,
        ...(capability === "image" ? { imageModel: model, imageChannelId: channelId || config.imageChannelId } : { videoModel: model, videoChannelId: channelId || config.videoChannelId }),
        model,
    };
    const cost = catalogModelCostFor(config, model, channelId);
    const fallback = cost?.defaultOptions || {};
    const preserved = resolveModelGenerationDefaults(
        next,
        model,
        capability,
        {
            size: config.size,
            imageResolution: config.imageResolution,
            quality: config.quality,
            count: config.count,
            imageParameters: JSON.stringify(config.imageParameters || {}),
            transparentBackground: config.imageParameters?.transparentBackground,
            videoSeconds: config.videoSeconds,
            vquality: config.vquality,
            videoGenerateAudio: config.videoGenerateAudio,
            videoWatermark: config.videoWatermark,
        },
        {
            size: fallback.size,
            quality: fallback.quality,
            count: fallback.count,
            vquality: fallback.vquality || fallback.resolution,
            videoSeconds: fallback.videoSeconds || fallback.seconds,
            videoGenerateAudio: fallback.videoGenerateAudio,
        },
    );
    const { imageParameters: preservedParameters, ...rest } = preserved;
    const patch: Partial<AiConfig> = { ...rest };
    if (typeof preservedParameters === "string") {
        const parsed = parseImageParameters(preservedParameters);
        const imageParameters: Record<string, string> = {};
        for (const [key, raw] of Object.entries(parsed)) imageParameters[key] = String(raw);
        patch.imageParameters = imageParameters;
    }
    if (capability === "video") {
        if (fallback.operation && fallback.operation !== "std" && fallback.operation !== "normal") patch.videoMode = fallback.operation;
    }
    return patch;
}

export function canvasModelSelectionPatch(config: AiConfig, model: string, channelId: string | undefined, capability: "image" | "video") {
    const patch = applyModelSelection(config, model, channelId, capability);
    const imageParameters =
        typeof patch.imageParameters === "string" ? patch.imageParameters : patch.imageParameters ? JSON.stringify(patch.imageParameters) : undefined;
    return {
        size: patch.size,
        quality: patch.quality,
        imageResolution: patch.imageResolution,
        imageParameters,
        count: patch.count ? Number(patch.count) || 1 : undefined,
        seconds: patch.videoSeconds,
        vquality: patch.vquality,
        generateAudio: patch.videoGenerateAudio,
        watermark: patch.videoWatermark,
        mode: patch.videoMode,
    };
}

export function modelGroupReferenceLimits(config: AiConfig, selected: string, capability: ModelCapability, requirements?: ModelRequirements): ModelReferenceLimits | undefined {
    if (capability !== "image" && capability !== "video") return undefined;
    const options = selectableModelsByCapability(config, capability);
    const selectedGroup = groupModelsByDisplayName(config, options).find((group) => group.models.includes(selected));
    const groupModels = selectedGroup?.models || (selected ? [selected] : []);
    if (!groupModels.length) return undefined;
    const compatibleModels = requirements ? groupModels.filter((model) => !modelCompatibilityError(config, model, requirements)) : groupModels;
    const models = compatibleModels.length ? compatibleModels : groupModels;
    return models.reduce<ModelReferenceLimits>(
        (limits, model) => {
            if (capability === "image") {
                const image = catalogImageProfile(config, model, config.imageChannelId);
                return { ...limits, maxImages: Math.max(limits.maxImages, image?.references.maxImages || 0) };
            }
            const references = catalogVideoCapability(config, model, config.videoChannelId)?.references;
            return {
                maxImages: Math.max(limits.maxImages, Number(references?.maxImages || 0)),
                maxVideos: Math.max(limits.maxVideos, Number(references?.maxVideos || 0)),
                maxAudios: Math.max(limits.maxAudios, Number(references?.maxAudios || 0)),
            };
        },
        { maxImages: 0, maxVideos: 0, maxAudios: 0 },
    );
}

export function modelRequestOptions(config: AiConfig, capability: ModelCapability): Record<string, unknown> {
    config = resolvedMediaConfig(config, capability, config.model || (capability === "image" ? config.imageModel : config.videoModel));
    switch (capability) {
        case "image": {
            const image = catalogImageProfile(config, config.model || config.imageModel, config.imageChannelId);
            if (!image) return {};
            const explicit = (value: string | undefined) => Boolean(value?.trim() && !["auto", "any"].includes(value.trim().toLowerCase()));
            const imageParametersText = typeof config.imageParameters === "string" ? config.imageParameters : JSON.stringify(config.imageParameters || {});
            const transparentBackground = typeof config.imageParameters === "object" && config.imageParameters ? config.imageParameters.transparentBackground : undefined;
            return (
                imageParameterRequest(image, {
                    imageParameters: imageParametersText,
                    size: config.size,
                    imageResolution: config.imageResolution,
                    quality: config.quality,
                    count: config.count,
                    transparentBackground,
                }) ?? {
                    ...(image.size.parameter !== "none" ? { size: config.size } : {}),
                    ...(explicit(config.imageResolution) ? { imageResolution: config.imageResolution } : {}),
                    ...(explicit(config.quality) ? { quality: config.quality } : {}),
                    ...(image.transparentBackground.supported && transparentBackground !== undefined ? { transparentBackground: transparentBackground === "true" } : {}),
                    count: Number(config.count),
                }
            );
        }
        case "video": {
            const video = catalogVideoCapability(config, config.model, config.videoChannelId);
            if (!video) return {};
            return {
                ...(video.ratios?.length ? { size: config.size } : {}),
                ...(video.durationSupported !== false ? { videoSeconds: Number(config.videoSeconds) } : {}),
                ...(video.resolutions?.length ? { vquality: config.vquality } : {}),
                ...(video.generateAudio?.supported ? { videoGenerateAudio: config.videoGenerateAudio === "true" } : {}),
                ...(video.watermark?.supported ? { videoWatermark: config.videoWatermark === "true" } : {}),
                ...(config.fpsBand ? { fpsBand: config.fpsBand } : {}),
            };
        }
        case "audio":
            return {
                audioMode: config.audioMode,
                audioVoice: config.audioVoice,
                audioFormat: config.audioFormat,
                audioSpeed: Number(config.audioSpeed),
                audioInstructions: config.audioInstructions,
            };
        default:
            return {};
    }
}

export { inferVideoOperation, resolveVideoOperation, resolvedMediaConfig };
