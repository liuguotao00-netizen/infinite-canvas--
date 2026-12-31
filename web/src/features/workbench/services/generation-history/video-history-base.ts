


import { GENERIC_VIDEO_REFERENCE_LIMITS, videoReferenceLimitsFor, type VideoReferenceLimitSet } from "@/shared/lib/video-input-plan";





import { type AiConfig } from "@/shared/lib/model-config-pure";


import { videoLogStore } from "@/shared/lib/generation-history-store";
import type { GenerationLog, GenerationLogConfig, GenerationResult } from "./video-workbench-types";

import { normalizeResolution, normalizeKlingMultiPrompts, normalizeKlingElementList, normalizeCharacterOrientation } from "./video-history-config";

/** 视频历史基础常量与结果快照构造：抽离供合并/归一化模块共用。 */

export type ReferenceLimitSet = VideoReferenceLimitSet;
export const GENERIC_REFERENCE_LIMITS: ReferenceLimitSet = GENERIC_VIDEO_REFERENCE_LIMITS;

export function referenceLimitsFor(config: AiConfig, model: string): ReferenceLimitSet {
    return videoReferenceLimitsFor(config, model);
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
        videoPromptExtend: config.videoPromptExtend,
        videoOutputFormat: config.videoOutputFormat,
        videoCameraFixed: config.videoCameraFixed,
        videoReturnLastFrame: config.videoReturnLastFrame,
        videoCharacterOrientation: normalizeCharacterOrientation(config.videoCharacterOrientation),
    };
}

