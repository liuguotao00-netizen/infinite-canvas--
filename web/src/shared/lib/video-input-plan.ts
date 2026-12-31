import {
    catalogVideoCapability,
    resolveVideoOperation,
    videoContractSupportsFrameReferences,
    videoOperationInputSupport,
    videoOperationDisplayLabel,
    type VideoOperationInputSupport,
} from "@/shared/lib/catalog-capability";
import type { CatalogVideoCapability, CatalogVideoModeLimit } from "@/shared/types/model-contracts";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { catalogModelProtocol } from "@/shared/lib/model-config-pure";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";

/** 视频工作台与画布共用的参考素材上限结构（与模型能力 references 对齐）。 */
export type VideoReferenceLimitSet = {
    images: number;
    videos: number;
    audios: number;
    imageMaxBytes: number;
    videoMaxBytes: number;
    audioMaxBytes: number;
    maxDurationMs: number;
    totalDurationMs: number;
    audioMaxDurationMs: number;
};

/** 开启服务端图片自动压缩时，可压缩位图（PNG/JPEG/WebP）的前端单图拦截上限（与后端 32MiB 解码上限严格一致）。 */
const COMPRESSIBLE_IMAGE_MAX_BYTES = 32 * 1024 * 1024;

const COMPRESSIBLE_IMAGE_MIME_SET = new Set(["image/png", "image/jpeg", "image/jpg", "image/webp"]);
const COMPRESSIBLE_IMAGE_EXT_RE = /\.(png|jpe?g|webp)$/i;

/** 判断图片是否为服务端支持无损扶正与自动压缩的位图格式（PNG/JPEG/WebP）。 */
function isCompressibleBitmapImage(mimeType?: string, fileName?: string): boolean {
    const normalizedMime = String(mimeType || "").trim().toLowerCase().split(";", 1)[0];
    if (normalizedMime) return COMPRESSIBLE_IMAGE_MIME_SET.has(normalizedMime);
    const name = String(fileName || "").trim();
    return Boolean(name && COMPRESSIBLE_IMAGE_EXT_RE.test(name));
}

/** 计算单张参考图的有效字节上限：服务端开启压缩且为可压缩位图时放宽至 32MiB（与模型上限取较大值）。 */
export function effectiveVideoReferenceImageMaxBytes(
    modelMaxBytes: number,
    mimeType: string | undefined,
    fileName: string | undefined,
    imageCompressEnabled: boolean,
): number {
    const base = modelMaxBytes > 0 ? modelMaxBytes : GENERIC_VIDEO_REFERENCE_LIMITS.imageMaxBytes;
    if (imageCompressEnabled && isCompressibleBitmapImage(mimeType, fileName)) {
        return Math.max(base, COMPRESSIBLE_IMAGE_MAX_BYTES);
    }
    return base;
}

export const GENERIC_VIDEO_REFERENCE_LIMITS: VideoReferenceLimitSet = {
    images: 10,
    videos: 3,
    audios: 3,
    imageMaxBytes: 30 * 1024 * 1024,
    videoMaxBytes: 50 * 1024 * 1024,
    audioMaxBytes: 15 * 1024 * 1024,
    maxDurationMs: 15_000,
    totalDurationMs: 15_000,
    audioMaxDurationMs: 15_000,
};

export function videoReferenceLimitsFor(config: AiConfig, model: string): VideoReferenceLimitSet {
    const video = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
    if (!video?.references) return GENERIC_VIDEO_REFERENCE_LIMITS;
    const refs = video.references;
    const maxVideoDurationSeconds = Number(refs.maxTotalVideoDurationSeconds || 0);
    const maxAudioDurationSeconds = Number(refs.maxTotalAudioDurationSeconds || 0);
    const videoDurationMs = maxVideoDurationSeconds ? maxVideoDurationSeconds * 1000 : GENERIC_VIDEO_REFERENCE_LIMITS.maxDurationMs;
    const audioDurationMs = maxAudioDurationSeconds ? maxAudioDurationSeconds * 1000 : videoDurationMs;
    return {
        images: Number(refs.maxImages || 0),
        videos: Number(refs.maxVideos || 0),
        audios: Number(refs.maxAudios || 0),
        imageMaxBytes: Number(refs.maxImageBytes || 0) || GENERIC_VIDEO_REFERENCE_LIMITS.imageMaxBytes,
        videoMaxBytes: Number(refs.maxVideoBytes || 0) || GENERIC_VIDEO_REFERENCE_LIMITS.videoMaxBytes,
        audioMaxBytes: Number(refs.maxAudioBytes || 0) || GENERIC_VIDEO_REFERENCE_LIMITS.audioMaxBytes,
        maxDurationMs: videoDurationMs,
        totalDurationMs: videoDurationMs,
        audioMaxDurationMs: audioDurationMs,
    };
}

export type VideoInputRefs = {
    references?: ReferenceImage[];
    firstFrame?: ReferenceImage | null;
    lastFrame?: ReferenceImage | null;
    videoReferences?: ReferenceVideo[];
    audioReferences?: ReferenceAudio[];
};

type VideoInputPlanOptions = {
    /** 画布节点显式模式/处理操作；为空时按工作台规则选择默认操作。 */
    operation?: string;
    /** 显式指定工作流渠道，避免画布与工作台重复判断协议。 */
    workflow?: boolean;
    /** 是否开启服务端图片自动压缩（开启时 PNG/JPEG/WebP 单图门槛放宽至 32MiB）。 */
    imageCompressEnabled?: boolean;
};

type VideoEffectiveRefs = {
    references: ReferenceImage[];
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
    videoReferences: ReferenceVideo[];
    audioReferences: ReferenceAudio[];
};

type VideoUnusedRefs = {
    references: ReferenceImage[];
    frames: ReferenceImage[];
    videoReferences: ReferenceVideo[];
    audioReferences: ReferenceAudio[];
};

export type VideoInputPlan = {
    capability: CatalogVideoCapability | null;
    workflowSelected: boolean;
    contractOperations: string[];
    selectedOperation: string;
    quoteOperation: string;
    modeLimit: CatalogVideoModeLimit | undefined;
    support: VideoOperationInputSupport;
    modelLimits: VideoReferenceLimitSet;
    /** 是否已联动服务端图片自动压缩策略。 */
    imageCompressEnabled: boolean;
    /** 模式与模型上限交集（图片总数，首尾帧计入）。 */
    imageLimit: number;
    effective: VideoEffectiveRefs;
    unused: VideoUnusedRefs;
    duplicateCount: number;
    effectiveCounts: { image: number; video: number; audio: number; text: number };
    /** 当前模式实际使用的参考视频时长（毫秒）；全部已知时可用于准确报价。 */
    referenceVideoDurationsMs?: number[];
    referenceVideoSeconds?: number;
    unusedMessage: string;
    warnings: string[];
    validationErrors: string[];
};

function normalizeOperationList(video: CatalogVideoCapability | null): string[] {
    return (video?.operations || []).map((item) => String(item || "").trim()).filter(Boolean);
}

/**
 * 工作台默认操作：模型支持参考输入时优先选择能承载素材的模式，避免首屏被 text_to_video 隐藏上传区。
 * 显式模式（config.videoMode）始终优先；失效或空模式回到该默认。
 */
function resolveWorkbenchVideoOperation(config: AiConfig, capability: CatalogVideoCapability | null, contractOperations: readonly string[]): string {
    const mode = String(config.videoMode || "").trim();
    if (mode && mode !== "draft" && contractOperations.includes(mode)) return mode;
    for (const preferred of ["reference_to_video", "image_to_video"]) {
        if (contractOperations.includes(preferred)) return preferred;
    }
    const defaultOperation = String(capability?.defaultOperation || "").trim();
    if (defaultOperation && contractOperations.includes(defaultOperation)) return defaultOperation;
    return contractOperations[0] || defaultOperation || "";
}

/** 按当前模式计算输入能力：合同 modeLimits.inputRoles 优先，其次 mode 回退；工作流或无合同保持宽松。 */
function videoInputSupportFor(video: CatalogVideoCapability | null, operation: string, workflowSelected = false): VideoOperationInputSupport {
    const contractOperations = normalizeOperationList(video);
    if (workflowSelected || !video || contractOperations.length === 0) {
        return { frames: workflowSelected || videoContractSupportsFrameReferences(video), images: true, videos: true, audios: true, roles: [] };
    }
    return videoOperationInputSupport(video, operation);
}

/** 图片上限交集：与服务端 ValidateVideoTask 一致，模型上限为 0 时模式声明不得放宽。 */
function videoOperationImageLimit(video: CatalogVideoCapability | null, operation: string, modelMaxImages: number): number {
    const model = Number(modelMaxImages || 0);
    const modeMax = Number(video?.modeLimits?.[operation]?.maxImages || 0);
    if (modeMax > 0 && model > 0) return Math.min(model, modeMax);
    return model > 0 ? model : 0;
}

function refKey(item: { id?: string; storageKey?: string; url?: string; dataUrl?: string }) {
    return String(item.storageKey || item.url || item.dataUrl || item.id || "").trim();
}

function dedupeRefs<T extends { id?: string; storageKey?: string; url?: string; dataUrl?: string }>(items: readonly T[]): { items: T[]; removed: number } {
    const seen = new Set<string>();
    const kept: T[] = [];
    let removed = 0;
    for (const item of items) {
        const key = refKey(item);
        if (key && seen.has(key)) {
            removed += 1;
            continue;
        }
        if (key) seen.add(key);
        kept.push(item);
    }
    return { items: kept, removed };
}

function describeUnused(unused: VideoUnusedRefs): string {
    const parts: string[] = [];
    if (unused.references.length) parts.push(`${unused.references.length} 张参考图`);
    if (unused.frames.length) parts.push(`${unused.frames.length} 个首尾帧`);
    if (unused.videoReferences.length) parts.push(`${unused.videoReferences.length} 个参考视频`);
    if (unused.audioReferences.length) parts.push(`${unused.audioReferences.length} 个参考音频`);
    return parts.join("、");
}

function unusedVideoReferencesMessage(plan: Pick<VideoInputPlan, "unused" | "selectedOperation">): string {
    const summary = describeUnused(plan.unused);
    if (!summary) return "";
    return `当前「${videoOperationDisplayLabel(plan.selectedOperation) || plan.selectedOperation}」模式不使用 ${summary}，已保留草稿，切回支持的模式可继续使用`;
}

/**
 * 视频规范输入唯一入口：模式选择、输入能力、交集限额、去重、顺序、有效引用、有效参考时长、报价计数与未参与引用
 * 全部从这里产出；画布面板/执行器/重试与工作台选择/展示/报价/提交/重试必须复用同一结果。
 */
export function planVideoInput(config: AiConfig, model: string, refs: VideoInputRefs = {}, options: VideoInputPlanOptions = {}): VideoInputPlan {
    const workflowSelected = options.workflow !== undefined
        ? Boolean(options.workflow)
        : isWorkflowProviderProtocol(catalogModelProtocol({ ...config, model, videoModel: model }, model, config.videoChannelId || config.activeChannelId));
    const capability = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
    const contractOperations = normalizeOperationList(capability);
    const selectedOperation = String(options.operation || "").trim() || resolveWorkbenchVideoOperation(config, capability, contractOperations);
    const modeLimit = selectedOperation ? capability?.modeLimits?.[selectedOperation] : undefined;
    const support = videoInputSupportFor(capability, selectedOperation, workflowSelected);
    const modelLimits = videoReferenceLimitsFor(config, model);
    const imageCompressEnabled = options.imageCompressEnabled ?? Boolean(config.imageCompressEnabled);
    const imageLimit = videoOperationImageLimit(capability, selectedOperation, modelLimits.images);

    const imageDeduped = dedupeRefs(refs.references || []);
    const videoDeduped = dedupeRefs(refs.videoReferences || []);
    const audioDeduped = dedupeRefs(refs.audioReferences || []);
    const firstFrame = refs.firstFrame || null;
    const lastFrame = refs.lastFrame || null;

    const unused: VideoUnusedRefs = { references: [], frames: [], videoReferences: [], audioReferences: [] };
    const effectiveImages = support.images ? imageDeduped.items : [];
    if (!support.images) unused.references.push(...imageDeduped.items);
    const effectiveFirst = support.frames ? firstFrame : null;
    const effectiveLast = support.frames ? lastFrame : null;
    if (!support.frames) unused.frames.push(...[firstFrame, lastFrame].filter((item): item is ReferenceImage => Boolean(item)));
    const effectiveVideos = support.videos ? videoDeduped.items : [];
    if (!support.videos) unused.videoReferences.push(...videoDeduped.items);
    const effectiveAudios = support.audios ? audioDeduped.items : [];
    if (!support.audios) unused.audioReferences.push(...audioDeduped.items);

    const effective: VideoEffectiveRefs = {
        references: effectiveImages,
        firstFrame: effectiveFirst,
        lastFrame: effectiveLast,
        videoReferences: effectiveVideos,
        audioReferences: effectiveAudios,
    };
    const imageCount = effectiveImages.length + (effectiveFirst ? 1 : 0) + (effectiveLast ? 1 : 0);
    const effectiveCounts = { image: imageCount, video: effectiveVideos.length, audio: effectiveAudios.length, text: 0 };
    const quoteOperation = resolveVideoOperation(
        { imageCount, referenceImageCount: effectiveImages.length, videoCount: effectiveVideos.length, audioCount: effectiveAudios.length, characterCount: 0 },
        config.videoMode === "draft" ? "draft" : selectedOperation,
    );
    const knownDurations = effectiveVideos.every((item) => Number.isFinite(Number(item.durationMs)) && Number(item.durationMs) > 0);
    const referenceVideoDurationsMs = effectiveVideos.length && knownDurations ? effectiveVideos.map((item) => Number(item.durationMs)) : undefined;
    // 与服务端报价/预占/结算统一：每个参考视频毫秒向上取整为秒后求和（不能先求和再取整）。
    const referenceVideoSeconds = referenceVideoDurationsMs
        ? referenceVideoDurationsMs.reduce((sum, ms) => sum + Math.ceil(ms / 1000), 0)
        : undefined;

    const unusedMessage = unusedVideoReferencesMessage({ unused, selectedOperation });
    const warnings: string[] = [];
    if (unusedMessage) warnings.push(unusedMessage);
    const validationErrors: string[] = [];
    if (support.images || support.frames) {
        if (imageLimit >= 0 && imageCount > imageLimit) {
            validationErrors.push(imageLimit > 0 ? `当前模式最多 ${imageLimit} 张图片（含首尾帧），当前 ${imageCount} 张` : "当前模式不支持图片引用");
        }
    }
    if (effectiveFirst && effectiveLast && refKey(effectiveFirst) && refKey(effectiveFirst) === refKey(effectiveLast)) {
        validationErrors.push("首帧和尾帧不能使用同一张图片");
    }
    if (support.videos && effectiveVideos.length > modelLimits.videos) {
        validationErrors.push(modelLimits.videos > 0 ? `参考视频最多 ${modelLimits.videos} 个` : "当前模型不支持参考视频");
    }
    if (support.audios && effectiveAudios.length > modelLimits.audios) {
        validationErrors.push(modelLimits.audios > 0 ? `参考音频最多 ${modelLimits.audios} 个` : "当前模型不支持参考音频");
    }

    return {
        capability,
        workflowSelected,
        contractOperations,
        selectedOperation,
        quoteOperation,
        modeLimit,
        support,
        modelLimits,
        imageCompressEnabled,
        imageLimit,
        effective,
        unused,
        duplicateCount: imageDeduped.removed + videoDeduped.removed + audioDeduped.removed,
        effectiveCounts,
        ...(referenceVideoDurationsMs ? { referenceVideoDurationsMs } : {}),
        ...(referenceVideoSeconds !== undefined ? { referenceVideoSeconds } : {}),
        unusedMessage,
        warnings,
        validationErrors,
    };
}

/** 提交前校验：与规范输入一致，不截断、不静默丢弃；联动服务端图片压缩开关放宽可压缩位图上限至 32MiB。 */
export function validateVideoInput(
    plan: VideoInputPlan,
    options?: { imageCompressEnabled?: boolean },
): string[] {
    const errors = [...plan.validationErrors];
    const limits = plan.modelLimits;
    const imageCompressEnabled = options?.imageCompressEnabled ?? plan.imageCompressEnabled;
    const effectiveImages = [
        ...plan.effective.references,
        ...(plan.effective.firstFrame ? [plan.effective.firstFrame] : []),
        ...(plan.effective.lastFrame ? [plan.effective.lastFrame] : []),
    ];
    for (const item of effectiveImages) {
        if (!item.bytes) continue;
        const maxBytes = effectiveVideoReferenceImageMaxBytes(limits.imageMaxBytes, item.type, item.name, imageCompressEnabled);
        if (item.bytes > maxBytes) {
            const nameHint = item.name ? `「${item.name}」` : "";
            errors.push(`参考图${nameHint}超过 ${Math.round(maxBytes / 1024 / 1024)}MB`);
            break;
        }
    }
    const oversizedVideo = plan.effective.videoReferences.find((item) => item.bytes && item.bytes > limits.videoMaxBytes);
    if (oversizedVideo) errors.push(`参考视频超过 ${Math.round(limits.videoMaxBytes / 1024 / 1024)}MB`);
    if (limits.maxDurationMs) {
        const totalVideoMs = plan.effective.videoReferences.reduce((sum, item) => sum + (item.durationMs || 0), 0);
        if (plan.effective.videoReferences.some((item) => item.durationMs && item.durationMs > limits.maxDurationMs) || totalVideoMs > limits.totalDurationMs) {
            errors.push(`参考视频时长不能超过 ${limits.maxDurationMs / 1000} 秒，总时长不超过 ${limits.totalDurationMs / 1000} 秒`);
        }
    }
    const oversizedAudio = plan.effective.audioReferences.find((item) => item.bytes && item.bytes > limits.audioMaxBytes);
    if (oversizedAudio) errors.push(`参考音频超过 ${Math.round(limits.audioMaxBytes / 1024 / 1024)}MB`);
    if (limits.audioMaxDurationMs) {
        const totalAudioMs = plan.effective.audioReferences.reduce((sum, item) => sum + (item.durationMs || 0), 0);
        if (plan.effective.audioReferences.some((item) => item.durationMs && item.durationMs > limits.audioMaxDurationMs) || totalAudioMs > limits.audioMaxDurationMs) {
            errors.push(`参考音频时长不能超过 ${limits.audioMaxDurationMs / 1000} 秒`);
        }
    }
    return errors;
}
