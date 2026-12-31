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
    catalogModelProtocol,
    channelIdForActiveModel,
    logicalModelIDForConfig,
    type AiConfig,
} from "@/shared/lib/model-config-pure";
import { resourceIdFromStorageKey } from "@/shared/api/resources";
import { getMediaBlob, uploadMediaFile } from "@/shared/media/file-storage";
import { getImageBlob, uploadImage } from "@/shared/media/image-storage";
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

function logicalCapabilityOptions(config: AiConfig, mode: BackendGenerationMode, generation?: Record<string, unknown>) {
    const channelId = channelIdForActiveModel(config);
    const cost = catalogModelCostFor(config, config.model, channelId);
    const spec = cost?.logicalCapabilitySpec as { options?: Record<string, unknown> } | undefined;
    if (mode === "image") {
        const values = imageParameterRequest(modelCapabilityConfigFor(config, config.model, channelId).image!, config, true);
        if (values) return values;
    }
    const effectiveVQuality =
        mode === "video" && generation && "vquality" in generation
            ? (typeof generation.vquality === "string" ? generation.vquality.trim() : generation.vquality)
            : config.vquality;
    const candidates: Record<string, unknown> =
        mode === "image"
            ? { size: config.size, quality: omittedImageQuality(config.quality), transparentBackground: config.transparentBackground === "true", count: Number(config.count) }
            : mode === "video"
              ? {
                    size: config.size,
                    videoSeconds: Number(config.videoSeconds),
                    ...(effectiveVQuality ? { vquality: effectiveVQuality } : {}),
                    videoGenerateAudio: config.videoGenerateAudio === "true",
                    videoWatermark: config.videoWatermark === "true",
                    ...(config.videoPromptExtend === "true" || config.videoPromptExtend === "false"
                        ? { videoPromptExtend: config.videoPromptExtend === "true" }
                        : {}),
                    ...(config.videoCameraFixed === "true" || config.videoCameraFixed === "false"
                        ? { videoCameraFixed: config.videoCameraFixed === "true" }
                        : {}),
                    ...(config.videoReturnLastFrame === "true" || config.videoReturnLastFrame === "false"
                        ? { videoReturnLastFrame: config.videoReturnLastFrame === "true" }
                        : {}),
                    ...(config.videoOutputFormat?.trim() ? { videoOutputFormat: config.videoOutputFormat.trim() } : {}),
                }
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
        if (video?.promptExtend?.supported) {
            const val = config.videoPromptExtend === "true" || config.videoPromptExtend === "false" ? config.videoPromptExtend : String(Boolean(video.promptExtend.default));
            input.videoPromptExtend = val;
        }
        if (video?.outputFormat?.supported) {
            const fmt = (config.videoOutputFormat || video.outputFormat.default || "").trim();
            if (fmt) input.videoOutputFormat = fmt;
        }
        if (video?.cameraFixed?.supported) {
            const val = config.videoCameraFixed === "true" || config.videoCameraFixed === "false" ? config.videoCameraFixed : String(Boolean(video.cameraFixed.default));
            input.videoCameraFixed = val;
        }
        if (video?.returnLastFrame?.supported) {
            const val = config.videoReturnLastFrame === "true" || config.videoReturnLastFrame === "false" ? config.videoReturnLastFrame : String(Boolean(video.returnLastFrame.default));
            input.videoReturnLastFrame = val;
        }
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
        const rawTransparent = resolved.imageParameters?.transparentBackground ?? resolved.transparentBackground;
        if (profile?.transparentBackground.supported && rawTransparent !== undefined && rawTransparent !== "") {
            input.transparentBackground = String(rawTransparent);
        }
        const imageParameters = profile?.parameters
            ? imageParameterRequest(
                  profile,
                  {
                      size: resolved.size,
                      quality: resolved.quality,
                      imageResolution: resolved.imageResolution,
                      count: resolved.count,
                      transparentBackground: typeof rawTransparent === "boolean" || typeof rawTransparent === "string" ? rawTransparent : undefined,
                      imageParameters: resolved.imageParameters,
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

function stripDataUrl(url?: string) {
    const trimmed = String(url || "").trim();
    return trimmed && !trimmed.startsWith("data:") ? trimmed : "";
}

/**
 * 参考图片准备策略：
 * 1. 已有服务端 resource: storageKey 时强制剥离 Base64 dataUrl，只传轻量引用；
 * 2. 外链 http(s) 直接透传；
 * 3. 本地未落库图片（data:/blob:/本地 storageKey）先走资源上传拿到 resource:<id>，绝不把大体积 Base64 塞进 /api/v1/tasks。
 */
export async function prepareBackendImageReference<T extends BackendMediaRef>(image: T): Promise<T> {
    const storageKey = String(image.storageKey || "").trim();
    if (resourceIdFromStorageKey(storageKey)) {
        return { ...image, storageKey, dataUrl: "", url: stripDataUrl(image.url) || undefined };
    }
    const sourceUrl = String(image.url || image.dataUrl || "").trim();
    if (/^https?:\/\//i.test(sourceUrl)) {
        return { ...image, url: sourceUrl, dataUrl: "" };
    }
    const blob = storageKey ? await getImageBlob(storageKey) : null;
    const uploadSource: string | Blob | null = blob || (sourceUrl.startsWith("data:") || sourceUrl.startsWith("blob:") ? sourceUrl : null);
    if (!uploadSource) {
        throw new Error("参考图片尚未保存，请重新上传后再生成");
    }
    try {
        const uploaded = await uploadImage(uploadSource);
        if (!resourceIdFromStorageKey(uploaded.storageKey)) {
            throw new Error("图片尚未同步到服务端资源存储");
        }
        return {
            ...image,
            storageKey: uploaded.storageKey,
            dataUrl: "",
            url: undefined,
            type: uploaded.mimeType || image.type,
            bytes: uploaded.bytes || image.bytes,
            width: uploaded.width || image.width,
            height: uploaded.height || image.height,
        };
    } catch (error) {
        throw new Error(error instanceof Error ? `参考图片上传失败：${error.message}` : "参考图片上传失败");
    }
}

/** 参考音视频准备策略：未落库本地音视频先上传换取 resource:<id>，不把 Base64 塞入任务请求体。 */
export async function prepareBackendMediaReference<T extends BackendMediaRef>(media: T): Promise<T> {
    const storageKey = String(media.storageKey || "").trim();
    if (resourceIdFromStorageKey(storageKey)) {
        return { ...media, storageKey, dataUrl: "", url: stripDataUrl(media.url) || undefined };
    }
    const sourceUrl = String(media.url || media.dataUrl || "").trim();
    if (/^https?:\/\//i.test(sourceUrl)) {
        return { ...media, url: sourceUrl, dataUrl: "" };
    }
    const blob = storageKey ? await getMediaBlob(storageKey) : null;
    const uploadSource: string | Blob | null = blob || (sourceUrl.startsWith("data:") || sourceUrl.startsWith("blob:") ? sourceUrl : null);
    if (!uploadSource) {
        throw new Error("参考媒体尚未保存，请重新上传后再生成");
    }
    try {
        const uploaded = await uploadMediaFile(uploadSource, media.name || "reference-media");
        if (!resourceIdFromStorageKey(uploaded.storageKey)) {
            throw new Error("媒体尚未同步到服务端资源存储");
        }
        return {
            ...media,
            storageKey: uploaded.storageKey,
            dataUrl: "",
            url: undefined,
            type: uploaded.mimeType || media.type,
            bytes: uploaded.bytes || media.bytes,
            width: uploaded.width || media.width,
            height: uploaded.height || media.height,
            durationMs: uploaded.durationMs || media.durationMs,
        };
    } catch (error) {
        throw new Error(error instanceof Error ? `参考媒体上传失败：${error.message}` : "参考媒体上传失败");
    }
}

/** 批量准备视频任务的全部参考图片、视频与音频引用，确保任务提交载荷始终轻量。 */
export async function prepareBackendVideoReferences(refs: BackendVideoRefs = {}): Promise<BackendVideoRefs> {
    const [references, firstFrame, lastFrame, videoReferences, audioReferences] = await Promise.all([
        Promise.all((refs.references || []).map((item) => prepareBackendImageReference(item))),
        refs.firstFrame ? prepareBackendImageReference(refs.firstFrame) : Promise.resolve(null),
        refs.lastFrame ? prepareBackendImageReference(refs.lastFrame) : Promise.resolve(null),
        Promise.all((refs.videoReferences || []).map((item) => prepareBackendMediaReference(item))),
        Promise.all((refs.audioReferences || []).map((item) => prepareBackendMediaReference(item))),
    ]);
    return { references, firstFrame, lastFrame, videoReferences, audioReferences };
}

function inputMediaPayload(item: BackendMediaRef, role?: string) {
    const payload: Record<string, unknown> = {};
    const storageKey = String(item.storageKey || "").trim();
    const rawUrl = String(item.url || "").trim();
    const rawDataUrl = String(item.dataUrl || "").trim();
    if (storageKey) payload.storageKey = storageKey;
    // 已有服务端 storageKey（如 resource:...）时，绝不附带庞大的 Base64 data URL，避免任务 JSON 请求体超过 1 MiB 上限。
    const effectiveUrl = storageKey
        ? (rawUrl && !rawUrl.startsWith("data:") ? rawUrl : "")
        : (rawUrl || rawDataUrl);
    if (effectiveUrl) payload.url = effectiveUrl;
    if (role) payload.role = role;
    return payload;
}

function videoTaskReferencePayload(refs: BackendVideoRefs = {}) {
    const referenceImages = [
        ...(refs.references || []).map((item) => inputMediaPayload(item)),
        ...(refs.firstFrame ? [inputMediaPayload(refs.firstFrame, "first_frame")] : []),
        ...(refs.lastFrame ? [inputMediaPayload(refs.lastFrame, "last_frame")] : []),
    ].filter((item) => item.storageKey || item.url);
    const videoPayload = (item: BackendMediaRef) => {
        const payload: Record<string, unknown> = { ...inputMediaPayload(item) };
        if (item.id) payload.id = item.id;
        if (item.name) payload.name = item.name;
        if (item.type) payload.type = item.type;
        if (item.bytes) payload.bytes = item.bytes;
        if (item.width) payload.width = item.width;
        if (item.height) payload.height = item.height;
        if (item.durationMs) payload.durationMs = item.durationMs;
        return payload;
    };
    const referenceVideos = (refs.videoReferences || []).map((item) => videoPayload(item)).filter((item) => item.storageKey || item.url);
    const audioPayload = (item: BackendMediaRef) => {
        const payload: Record<string, unknown> = { ...inputMediaPayload(item) };
        if (item.id) payload.id = item.id;
        if (item.name) payload.name = item.name;
        if (item.type) payload.type = item.type;
        if (item.bytes) payload.bytes = item.bytes;
        if (item.durationMs) payload.durationMs = item.durationMs;
        return payload;
    };
    const referenceAudios = (refs.audioReferences || []).map((item) => audioPayload(item)).filter((item) => item.storageKey || item.url);
    return { referenceImages, referenceVideos, referenceAudios };
}

function omittedImageQuality(value: string | undefined) {
    const normalized = String(value || "").trim().toLowerCase();
    return !normalized || normalized === "auto" || normalized === "any" ? undefined : value;
}

function parsePositiveIntegerFps(raw: unknown): number | undefined {
    const text = String(raw ?? "").trim();
    if (!/^\d+$/.test(text)) return undefined;
    const value = Number(text);
    return Number.isSafeInteger(value) && value > 0 ? value : undefined;
}

/** 视频增强（或声明 user_select 帧率策略的处理模型）经通用面板选择精确整数帧率时，补齐命名空间 providerOptions[protocol].fps，避免 Execute 态 400。 */
function applyVideoEnhanceFpsProviderOption(
    config: AiConfig,
    model: string,
    effectiveOperation: string,
    metadata: Record<string, unknown>,
) {
    const explicitFps = parsePositiveIntegerFps(config.fpsBand);
    if (explicitFps === undefined) return;
    const channelId = config.videoChannelId || config.activeChannelId || channelIdForActiveModel({ ...config, model });
    const baseVideo = catalogVideoCapability(config, model, channelId);
    if (effectiveOperation === "depth" || baseVideo?.defaultOperation === "depth") return;
    const isEnhanceOperation = effectiveOperation === "enhance" && baseVideo?.processing?.fpsPolicy !== "keep_source";
    const hasUserSelectProcessing = baseVideo?.processing?.fpsPolicy === "user_select";
    if (!isEnhanceOperation && !hasUserSelectProcessing) return;
    const protocol = catalogModelProtocol(config, model, channelId).trim();
    if (!protocol) return;
    const existingProviderOptions =
        metadata.providerOptions && typeof metadata.providerOptions === "object" && !Array.isArray(metadata.providerOptions)
            ? (metadata.providerOptions as Record<string, unknown>)
            : undefined;
    const existingScoped =
        existingProviderOptions?.[protocol] &&
        typeof existingProviderOptions[protocol] === "object" &&
        !Array.isArray(existingProviderOptions[protocol])
            ? (existingProviderOptions[protocol] as Record<string, unknown>)
            : undefined;
    const hasExistingFps =
        existingScoped !== undefined &&
        existingScoped.fps !== undefined &&
        existingScoped.fps !== null &&
        String(existingScoped.fps).trim() !== "";
    if (hasExistingFps) return;
    metadata.providerOptions = {
        ...(existingProviderOptions || {}),
        [protocol]: {
            ...(existingScoped || {}),
            fps: explicitFps,
        },
    };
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
        videoDraftReferenceOnly?: boolean;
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
            generation.vquality = options.draftResolution || "";
        }
    }
    const operation = mode === "video" ? String(generation.operation || "video") : mode;
    const metadata: Record<string, unknown> = {};
    if (mode === "video" && options.draft) {
        metadata.videoDraft = true;
        if (options.videoDraftReferenceOnly) metadata.videoDraftReferenceOnly = true;
    }
    if (mode === "video" && options.draftTaskId) metadata.videoDraftSourceTaskId = options.draftTaskId;
    if (mode === "video") metadata.videoEditOperation = operation;
    if (options.taskMetadata) Object.assign(metadata, options.taskMetadata);
    if (mode === "video" && !options.draft && !options.draftTaskId) {
        const effectiveOperation = String(metadata.videoEditOperation || operation || "").trim();
        applyVideoEnhanceFpsProviderOption(config, model, effectiveOperation, metadata);
    }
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
            ...(logicalModelId ? { capabilityOptions: logicalCapabilityOptions(config, mode, generation) } : {}),
            ...media,
            ...(Object.keys(metadata).length ? { metadata } : {}),
        },
    };
}
