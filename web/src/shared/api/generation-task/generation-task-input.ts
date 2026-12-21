import {
    catalogVideoCapability,
    resolveVideoCapabilityRatio,
    resolveVideoOperation,
    videoGenerateAudioSupported,
    videoProfileForOperation,
} from "@/shared/lib/catalog-capability";
import { withPreservedImageConfig } from "@/shared/lib/image-config-preserve";
import { imageParameterRequest } from "@/shared/lib/image-parameters";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { boolConfig } from "@/shared/lib/seedance-video";
import { modelCapabilityConfigFor } from "@/shared/lib/model-capabilities";
import {
    catalogModelCostFor,
    channelIdForActiveModel,
    logicalModelIDForConfig,
    type AiConfig,
} from "@/shared/lib/model-config-pure";
import type { BackendGenerationMode, BackendMediaRef, BackendVideoRefs, CreateTaskBody } from "./generation-task-types";

function normalizeVideoResolution(value: string | undefined) {
    const resolution = String(value || "").trim();
    if (!resolution || resolution.toLowerCase() === "auto") return resolution;
    if (/k$/i.test(resolution)) return resolution.toLowerCase();
    if (/^\d+p$/i.test(resolution)) return resolution.toLowerCase();
    return resolution;
}

function activeModel(config: AiConfig, mode: BackendGenerationMode) {
    if (mode === "video") return config.model || config.videoModel;
    if (mode === "image") return config.model || config.imageModel;
    return config.model || config.audioModel;
}

const forbiddenProviderConfigKeys = ["baseUrl", "apiKey", "secretKey", "headers", "interfaceType", "channelMode"] as const;

function sanitizeProviderGeneration(generation: Record<string, unknown>) {
    const safe = { ...generation };
    for (const key of forbiddenProviderConfigKeys) delete safe[key];
    return safe;
}

/**
 * 供应商字段只进 input.config。
 * 本地/自定义渠道已下线：仅发送系统渠道 channelId + model + 创作参数，绝不发送任何凭据字段。
 */
export function withTaskProvider(config: AiConfig, model: string, generation: Record<string, unknown> = {}): Record<string, unknown> {
    const name = model.trim();
    const safeGeneration = sanitizeProviderGeneration(generation);
    const channelId = channelIdForActiveModel(config);
    const cost = catalogModelCostFor(config, name, channelId);
    const logicalModelId = cost?.logicalModelId?.trim() || logicalModelIDForConfig(config, name, channelId);
    if (logicalModelId) {
        return {
            ...safeGeneration,
            ...(cost?.capabilityConfig ? { capabilityConfig: cost.capabilityConfig } : {}),
        };
    }
    if (!channelId) throw new Error("缺少模型渠道");
    return {
        ...safeGeneration,
        channelId,
        model: name,
        ...(cost?.capabilityConfig ? { capabilityConfig: cost.capabilityConfig } : {}),
    };
}

function logicalCapabilityOptions(config: AiConfig, mode: BackendGenerationMode) {
    const channelId = channelIdForActiveModel(config);
    const cost = catalogModelCostFor(config, config.model, channelId);
    const spec = cost?.logicalCapabilitySpec as { options?: Record<string, unknown> } | undefined;
    if (mode === "image") {
        const values = imageParameterRequest(
            modelCapabilityConfigFor(config, config.model, channelId).image!,
            { ...config, imageParameters: typeof config.imageParameters === "string" ? config.imageParameters : JSON.stringify(config.imageParameters || {}) },
            true,
        );
        if (values) return values;
    }
    const candidates: Record<string, unknown> =
        mode === "image"
            ? { size: config.size, quality: omittedImageQuality(config.quality), transparentBackground: config.transparentBackground === "true", count: Number(config.count) }
            : mode === "video"
              ? { size: config.size, videoSeconds: Number(config.videoSeconds), vquality: config.vquality, videoGenerateAudio: config.videoGenerateAudio === "true", videoWatermark: config.videoWatermark === "true" }
              : mode === "audio"
                ? { audioVoice: config.audioVoice, audioFormat: config.audioFormat, audioSpeed: Number(config.audioSpeed), audioLanguage: config.audioLanguage, audioDialect: config.audioDialect }
                : {};
    return Object.fromEntries(Object.entries(candidates).filter(([key]) => Boolean(spec?.options?.[key])));
}

/** 创作参数。调用方把它放进 input.config，不单独作为 CreateTask 顶层。 */
function generationOptions(config: AiConfig, mode: BackendGenerationMode, refs: BackendVideoRefs = {}): Record<string, unknown> {
    if (mode === "video") {
        const model = config.model || config.videoModel;
        const baseVideo = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
        const imageCount = (refs.references?.length || 0) + (refs.firstFrame ? 1 : 0) + (refs.lastFrame ? 1 : 0);
        const operation = resolveVideoOperation(
            {
                imageCount,
                videoCount: refs.videoReferences?.length || 0,
                audioCount: refs.audioReferences?.length || 0,
                characterCount: 0,
            },
            config.videoMode,
        );
        const video = videoProfileForOperation(baseVideo, operation) || baseVideo;
        const ratios = video?.ratios || [];
        const size = ratios.length ? resolveVideoCapabilityRatio(video, config.size) : undefined;
        const resolution = normalizeVideoResolution(config.vquality);
        const input: Record<string, unknown> = {
            videoSeconds: config.videoSeconds ?? "",
            vquality: resolution,
            operation,
        };
        if (size) input.size = size;
        if (videoGenerateAudioSupported(video)) input.videoGenerateAudio = String(boolConfig(config.videoGenerateAudio, false));
        if (video?.watermark?.supported) input.videoWatermark = String(boolConfig(config.videoWatermark, false));
        if (config.videoNegativePrompt?.trim()) input.videoNegativePrompt = config.videoNegativePrompt.trim();
        return input;
    }

    if (mode === "image") {
        const resolved = withPreservedImageConfig(config);
        const model = resolved.model || resolved.imageModel;
        const profile = catalogImageProfile(resolved, model, resolved.imageChannelId);
        const input: Record<string, unknown> = {
            count: String(Math.max(1, Math.floor(Math.abs(Number(resolved.count)) || 1))),
        };
        if (profile?.size.parameter !== "none" && resolved.size) input.size = resolved.size;
        const quality = omittedImageQuality(resolved.quality);
        if (quality) input.quality = quality;
        const imageResolution = omittedImageQuality(resolved.imageResolution);
        if (imageResolution) input.imageResolution = imageResolution;
        if (profile?.transparentBackground.supported && resolved.imageParameters?.transparentBackground) {
            input.transparentBackground = resolved.imageParameters.transparentBackground;
        }
        const imageParameters = profile?.parameters
            ? imageParameterRequest(
                  profile,
                  {
                      size: resolved.size,
                      quality: resolved.quality,
                      imageResolution: resolved.imageResolution,
                      count: resolved.count,
                      transparentBackground: resolved.imageParameters?.transparentBackground,
                      imageParameters: JSON.stringify(resolved.imageParameters || {}),
                  },
                  true,
              )
            : undefined;
        if (imageParameters && Object.keys(imageParameters).length) input.imageParameters = imageParameters;
        return input;
    }

    return {
        audioMode: config.audioMode || "tts",
        audioVoice: config.audioVoice,
        audioFormat: config.audioFormat,
        audioSpeed: config.audioSpeed,
        audioInstructions: config.audioInstructions,
        audioLanguage: config.audioLanguage,
        audioDialect: config.audioDialect,
        systemPrompt: config.systemPrompt || undefined,
    };
}

function inputMediaPayload(item: BackendMediaRef, role?: string) {
    const payload: Record<string, unknown> = {};
    const storageKey = String(item.storageKey || "").trim();
    const url = String(item.url || item.dataUrl || "").trim();
    if (storageKey) payload.storageKey = storageKey;
    if (url) payload.url = url;
    if (role) payload.role = role;
    return payload;
}

function videoTaskReferencePayload(refs: BackendVideoRefs = {}) {
    const referenceImages = [
        ...(refs.references || []).map((item) => inputMediaPayload(item)),
        ...(refs.firstFrame ? [inputMediaPayload(refs.firstFrame, "first_frame")] : []),
        ...(refs.lastFrame ? [inputMediaPayload(refs.lastFrame, "last_frame")] : []),
    ].filter((item) => item.storageKey || item.url);
    const referenceVideos = (refs.videoReferences || []).map((item) => inputMediaPayload(item)).filter((item) => item.storageKey || item.url);
    const referenceAudios = (refs.audioReferences || []).map((item) => inputMediaPayload(item)).filter((item) => item.storageKey || item.url);
    return { referenceImages, referenceVideos, referenceAudios };
}

function omittedImageQuality(value: string | undefined) {
    const normalized = String(value || "").trim().toLowerCase();
    return !normalized || normalized === "auto" || normalized === "any" ? undefined : value;
}

/** input.config：系统渠道或本地直连凭证，加上当前模式的创作参数。 */
export function backendProviderConfig(config: AiConfig, mode: BackendGenerationMode, refs: BackendVideoRefs = {}): Record<string, unknown> {
    return withTaskProvider(config, activeModel(config, mode), generationOptions(config, mode, refs));
}

export function backendGenerationTaskInput(
    config: AiConfig,
    mode: BackendGenerationMode,
    prompt: string,
    options: {
        type: CreateTaskBody["type"];
        refs?: BackendVideoRefs;
        source?: string;
        sourceId?: string;
        nodeId?: string;
        clientTaskId?: string;
        idempotencyKey?: string;
        draft?: boolean;
        draftTaskId?: string;
        draftResolution?: string;
        finalizeResolution?: string;
        taskMetadata?: Record<string, unknown>;
    },
): CreateTaskBody {
    const model = activeModel(config, mode);
    let generation: Record<string, unknown>;
    if (options.draftTaskId) {
        generation = {
            vquality: options.finalizeResolution || normalizeVideoResolution(config.vquality),
            videoSeconds: config.videoSeconds,
            videoWatermark: String(boolConfig(config.videoWatermark, false)),
        };
    } else {
        generation = generationOptions(config, mode, options.refs);
        if (options.draft) {
            generation.draft = true;
            if (options.draftResolution) {
                generation.vquality = options.draftResolution;
            }
        }
    }
    const operation = mode === "video" ? String(generation.operation || "video") : mode;
    const metadata: Record<string, unknown> = {};
    if (mode === "video" && options.draft) metadata.videoDraft = true;
    if (mode === "video" && options.draftTaskId) metadata.videoDraftSourceTaskId = options.draftTaskId;
    if (mode === "video") metadata.videoEditOperation = operation;
    if (options.taskMetadata) Object.assign(metadata, options.taskMetadata);
    const media =
        mode === "video"
            ? videoTaskReferencePayload(options.refs)
            : mode === "image"
              ? { referenceImages: [], referenceVideos: [], referenceAudios: [] }
              : { referenceImages: [], referenceVideos: [], referenceAudios: [] };
    const logicalModelId = logicalModelIDForConfig(config, model);
    return {
        type: options.type,
        operation,
        prompt,
        ...(logicalModelId ? { logicalModelId } : {}),
        source: options.source,
        sourceId: options.sourceId,
        nodeId: options.nodeId,
        clientTaskId: options.clientTaskId,
        ...(options.idempotencyKey ? { idempotencyKey: options.idempotencyKey } : {}),
        input: {
            mode,
            prompt,
            config: withTaskProvider(config, model, generation),
            ...(logicalModelId ? { capabilityOptions: logicalCapabilityOptions(config, mode) } : {}),
            ...media,
            ...(Object.keys(metadata).length ? { metadata } : {}),
        },
    };
}
