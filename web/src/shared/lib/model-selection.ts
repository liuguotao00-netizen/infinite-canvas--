import type { ImageParameterValue } from "@/shared/types/image-capability";
import { catalogVideoCapability, resolveVideoOperation, videoDraftSupportsReferenceOnly, videoProfileForOperation, videoSecondsAllowed, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { imageParameterRequest, parseImageParameters } from "@/shared/lib/image-parameters";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { groupModelsByDisplayName } from "@/shared/lib/model-image-selection";
import { preserveImageSettings, preserveVideoBoolean, preserveVideoSettings, resolvedMediaConfig } from "@/shared/lib/media-settings";
import { catalogModelCostFor, catalogModelProtocol, selectableModelsByCapability, type AiConfig, type ModelCapability } from "@/shared/lib/model-config-pure";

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



type ModelGenerationDefaults = Pick<
    AiConfig,
    | "size"
    | "imageResolution"
    | "quality"
    | "count"
    | "videoSeconds"
    | "vquality"
    | "videoGenerateAudio"
    | "videoWatermark"
    | "videoPromptExtend"
    | "videoOutputFormat"
    | "videoCameraFixed"
    | "videoReturnLastFrame"
> & {
    imageParameters?: Record<string, ImageParameterValue> | string;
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





function doubaoAudioInputError(input: ModelInputSummary) {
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

function compatibleModelInGroup(config: AiConfig, models: string[], requirements?: ModelRequirements, preferred?: string) {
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



export function resolveModelGenerationDefaults(
    config: AiConfig,
    model: string,
    capability: "image" | "video" | undefined,
    explicit: Partial<ModelGenerationDefaults> = {},
    fallback: Partial<ModelGenerationDefaults> = {},
): Partial<ModelGenerationDefaults> {
    if (!capability) return {};
    const cost = catalogModelCostFor(config, model, capability === "video" ? config.videoChannelId : config.imageChannelId);
    const hasModelCapabilityProfile = Boolean(cost?.capabilityConfig);
    const source = <K extends keyof ModelGenerationDefaults>(key: K): ModelGenerationDefaults[K] | undefined =>
        explicit[key] ?? (hasModelCapabilityProfile ? undefined : fallback[key]);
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
        const outputFormatValues = video.outputFormat?.supported ? video.outputFormat.values || [] : [];
        const rawOutputFormat = (source("videoOutputFormat") || "").trim();
        const resolvedOutputFormat = video.outputFormat?.supported
            ? outputFormatValues.find((v) => v.toLowerCase() === rawOutputFormat.toLowerCase()) || video.outputFormat.default || outputFormatValues[0] || ""
            : "";
        return {
            videoSeconds: normalized.seconds,
            size: normalized.ratio,
            vquality: normalized.resolution || "",
            videoGenerateAudio: preserveVideoBoolean(video.generateAudio?.supported, video.generateAudio?.default, source("videoGenerateAudio")),
            videoWatermark: preserveVideoBoolean(video.watermark?.supported, video.watermark?.default, source("videoWatermark")),
            videoPromptExtend: video.promptExtend?.supported ? preserveVideoBoolean(true, video.promptExtend.default, source("videoPromptExtend")) : "",
            videoCameraFixed: video.cameraFixed?.supported ? preserveVideoBoolean(true, video.cameraFixed.default, source("videoCameraFixed")) : "",
            videoReturnLastFrame: video.returnLastFrame?.supported ? preserveVideoBoolean(true, video.returnLastFrame.default, source("videoReturnLastFrame")) : "",
            videoOutputFormat: resolvedOutputFormat,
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
    const rawTransparent = config.imageParameters?.transparentBackground ?? config.transparentBackground;
    const preserved = resolveModelGenerationDefaults(
        next,
        model,
        capability,
        {
            size: config.size,
            imageResolution: config.imageResolution,
            quality: config.quality,
            count: config.count,
            imageParameters: config.imageParameters || {},
            transparentBackground: rawTransparent === undefined || rawTransparent === "" ? undefined : String(rawTransparent),
            videoSeconds: config.videoSeconds,
            vquality: config.vquality,
            videoGenerateAudio: config.videoGenerateAudio,
            videoWatermark: config.videoWatermark,
            videoPromptExtend: config.videoPromptExtend,
            videoOutputFormat: config.videoOutputFormat,
            videoCameraFixed: config.videoCameraFixed,
            videoReturnLastFrame: config.videoReturnLastFrame,
        },
        {
            size: fallback.size,
            quality: fallback.quality,
            count: fallback.count,
            vquality: fallback.vquality,
            videoSeconds: fallback.videoSeconds,
            videoGenerateAudio: fallback.videoGenerateAudio,
            videoWatermark: fallback.videoWatermark,
            videoPromptExtend: fallback.videoPromptExtend,
            videoOutputFormat: fallback.videoOutputFormat,
            videoCameraFixed: fallback.videoCameraFixed,
            videoReturnLastFrame: fallback.videoReturnLastFrame,
        },
    );
    const { imageParameters: preservedParameters, ...rest } = preserved;
    const patch: Partial<AiConfig> = { ...rest };
    if (preservedParameters !== undefined) {
        patch.imageParameters = parseImageParameters(preservedParameters);
    }
    if (capability === "video") {
        const video = catalogVideoCapability(next, model, channelId || config.videoChannelId);
        const operations = (video?.operations || []).map((item) => String(item || "").trim()).filter(Boolean);
        if (config.videoMode === "draft") {
            if (!videoSupportsDraftFinalize(video)) {
                patch.videoMode = "";
            }
        } else if (config.videoMode && operations.length > 0 && !operations.includes(config.videoMode)) {
            patch.videoMode = "";
        }
    }
    return patch;
}

export function canvasModelSelectionPatch(config: AiConfig, model: string, channelId: string | undefined, capability: "image" | "video") {
    const patch = applyModelSelection(config, model, channelId, capability);
    const imageParameters = patch.imageParameters ? parseImageParameters(patch.imageParameters) : undefined;
    const videoDraftCleanup =
        capability === "video"
            ? (() => {
                  const nextConfig: AiConfig = { ...config, videoModel: model, videoChannelId: channelId || config.videoChannelId, model };
                  const video = catalogVideoCapability(nextConfig, model, channelId || config.videoChannelId);
                  if (!videoSupportsDraftFinalize(video)) {
                      return { videoDraft: false, videoDraftReferenceOnly: undefined };
                  }
                  if (!videoDraftSupportsReferenceOnly(video)) {
                      return { videoDraftReferenceOnly: undefined };
                  }
                  return {};
              })()
            : {};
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
        promptExtend: patch.videoPromptExtend,
        outputFormat: patch.videoOutputFormat,
        cameraFixed: patch.videoCameraFixed,
        returnLastFrame: patch.videoReturnLastFrame,
        ...("videoMode" in patch ? { mode: patch.videoMode } : {}),
        ...videoDraftCleanup,
    };
}



export function modelRequestOptions(config: AiConfig, capability: ModelCapability): Record<string, unknown> {
    config = resolvedMediaConfig(config, capability, config.model || (capability === "image" ? config.imageModel : config.videoModel));
    switch (capability) {
        case "image": {
            const image = catalogImageProfile(config, config.model || config.imageModel, config.imageChannelId);
            if (!image) return {};
            const explicit = (value: string | undefined) => Boolean(value?.trim() && !["auto", "any"].includes(value.trim().toLowerCase()));
            const rawTransparent =
                (typeof config.imageParameters === "object" && config.imageParameters ? config.imageParameters.transparentBackground : undefined) ?? config.transparentBackground;
            return (
                imageParameterRequest(image, {
                    imageParameters: config.imageParameters,
                    size: config.size,
                    imageResolution: config.imageResolution,
                    quality: config.quality,
                    count: config.count,
                    transparentBackground: typeof rawTransparent === "boolean" || typeof rawTransparent === "string" ? rawTransparent : undefined,
                }) ?? {
                    ...(image.size.parameter !== "none" ? { size: config.size } : {}),
                    ...(explicit(config.imageResolution) ? { imageResolution: config.imageResolution } : {}),
                    ...(explicit(config.quality) ? { quality: config.quality } : {}),
                    ...(image.transparentBackground.supported && rawTransparent !== undefined && rawTransparent !== ""
                        ? { transparentBackground: rawTransparent === true || rawTransparent === "true" }
                        : {}),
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
                ...(video.promptExtend?.supported
                    ? { videoPromptExtend: config.videoPromptExtend === "true" || (config.videoPromptExtend !== "false" && Boolean(video.promptExtend.default)) }
                    : {}),
                ...(video.cameraFixed?.supported
                    ? { videoCameraFixed: config.videoCameraFixed === "true" || (config.videoCameraFixed !== "false" && Boolean(video.cameraFixed.default)) }
                    : {}),
                ...(video.returnLastFrame?.supported
                    ? { videoReturnLastFrame: config.videoReturnLastFrame === "true" || (config.videoReturnLastFrame !== "false" && Boolean(video.returnLastFrame.default)) }
                    : {}),
                ...(video.outputFormat?.supported && (config.videoOutputFormat || video.outputFormat.default)
                    ? { videoOutputFormat: (config.videoOutputFormat || video.outputFormat.default || "").trim() }
                    : {}),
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

export { resolveVideoOperation };
