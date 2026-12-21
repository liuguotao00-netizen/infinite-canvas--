


import { catalogVideoCapability, videoReferenceLimits } from "@/shared/lib/catalog-capability";






import { type AiConfig } from "@/shared/lib/model-config-pure";


import { videoLogStore } from "@/shared/lib/generation-history-store";
import type { GenerationLog, GenerationLogConfig, GenerationResult } from "./video-workbench-types";

import { normalizeResolution, normalizeKlingMultiPrompts, normalizeKlingElementList, normalizeCharacterOrientation } from "./video-history-config";

/** 视频历史基础常量与结果快照构造：抽离供合并/归一化模块共用。 */

export type ReferenceLimitSet = {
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
export const GENERIC_REFERENCE_LIMITS: ReferenceLimitSet = {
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

export function referenceLimitsFor(config: AiConfig, model: string): ReferenceLimitSet {
    const video = catalogVideoCapability(config, model, config.videoChannelId || config.activeChannelId);
    if (!video?.references) return GENERIC_REFERENCE_LIMITS;
    const limits = videoReferenceLimits(video);
    const videoDurationMs = limits.maxVideoDurationSeconds ? limits.maxVideoDurationSeconds * 1000 : GENERIC_REFERENCE_LIMITS.maxDurationMs;
    const audioDurationMs = limits.maxAudioDurationSeconds ? limits.maxAudioDurationSeconds * 1000 : videoDurationMs;
    return {
        images: limits.images,
        videos: limits.videos,
        audios: limits.audios,
        imageMaxBytes: limits.imageMaxBytes || GENERIC_REFERENCE_LIMITS.imageMaxBytes,
        videoMaxBytes: limits.videoMaxBytes || GENERIC_REFERENCE_LIMITS.videoMaxBytes,
        audioMaxBytes: limits.audioMaxBytes || GENERIC_REFERENCE_LIMITS.audioMaxBytes,
        maxDurationMs: videoDurationMs,
        totalDurationMs: videoDurationMs,
        audioMaxDurationMs: audioDurationMs,
    };
}

export const logStore = videoLogStore;



export function createResultFromLog(log: GenerationLog, status: GenerationResult["status"]): GenerationResult {
    return {
        id: log.id,
        status,
        taskLogId: log.id,
        createdAt: log.createdAt,
        prompt: log.prompt,
        model: log.model,
        config: log.config,
        references: log.references || [],
        firstFrame: log.firstFrame || null,
        lastFrame: log.lastFrame || null,
        videoReferences: log.videoReferences || [],
        audioReferences: log.audioReferences || [],
        taskCount: log.taskCount,
        durationMs: log.durationMs,
        progress: log.task?.progress,
        task: log.task,
        video: log.video,
        error: log.error,
        errorDiagnostics: log.errorDiagnostics,
        lastPolledAt: log.lastPolledAt,
    };
}

export function buildDisplayConfig(config: AiConfig, model: string): GenerationLogConfig {
    return {
        activeChannelId: config.activeChannelId,
        videoChannelId: config.videoChannelId,
        model: config.model,
        videoModel: config.videoModel || model,
        size: config.size,
        vquality: normalizeResolution(config.vquality),
        videoSeconds: config.videoSeconds,
        videoMode: config.videoMode,
        videoNegativePrompt: config.videoNegativePrompt,
        videoMultiShot: config.videoMultiShot,
        videoShotType: config.videoShotType,
        videoMultiPrompt: normalizeKlingMultiPrompts(config.videoMultiPrompt),
        videoElementList: normalizeKlingElementList(config.videoElementList),
        videoGenerateAudio: config.videoGenerateAudio,
        videoWatermark: config.videoWatermark,
        videoCharacterOrientation: normalizeCharacterOrientation(config.videoCharacterOrientation),
    };
}

