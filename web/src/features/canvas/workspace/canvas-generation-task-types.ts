
import { type AssetGenerationInfo } from "@/shared/lib/asset-generation";


import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { resolvedMediaConfig } from "@/shared/lib/media-settings";

import type { CanvasAudioTask } from "@/shared/api/audio";
import { mediaFromGenerationTask } from "@/shared/api/generation-task/generation-task-media";
import { type GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import type { CanvasImageTask } from "@/shared/api/image";
import type { VideoResponse } from "@/shared/api/video";



import type { UploadedImage } from "@/shared/media/image-storage";
import { catalogModelProtocol, channelIdForActiveModel, defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";




import { buildNodeConfig } from "./components/canvas-node-prompt-config";
import type { CanvasNodeGenerationMode } from "./components/canvas-node-prompt-panel";


import { type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";



import { generationTaskCompletedStatus } from "@/shared/generation-runtime";










/** 画布生成任务公共类型与状态/媒体解析辅助，供图片、视频、音频与工作流应用逻辑共享。 */
export type CanvasTaskMediaSize = { mediaSize?: { content: string; width: number; height: number } };
export type CanvasNodeTaskRun = CanvasTaskMediaSize & {
    id: string;
    controller: AbortController;
    submission?: Promise<CanvasImageTask | CanvasAudioTask | VideoResponse>;
    task?: (CanvasImageTask | CanvasAudioTask | VideoResponse) & CanvasTaskMediaSize;
    backend?: CanvasNodeMetadata["taskBackend"];
    stopping?: boolean;
    preparing?: number;
    generation?: number;
    /** 该运行在 shared/generation-runtime 登记的版本与控制器归属。 */
    runtimeVersion?: number;
    runtimeManaged?: boolean;
};

export type CanvasSummaryCarrier = {
    id?: string;
    status?: string;
    prompt?: string;
    source?: string;
    storageKey?: string;
    mimeType?: string;
    bytes?: number;
    width?: number;
    height?: number;
    text?: string;
    resultJson?: string;
    outputs?: GenerationTask["outputs"];
    imageStorage?: Array<UploadedImage | null> | null;
    generation?: AssetGenerationInfo;
};

export type CanvasImageApplyTask = CanvasImageTask & CanvasTaskMediaSize & CanvasSummaryCarrier;
export type CanvasVideoApplyTask = VideoResponse & CanvasTaskMediaSize & CanvasSummaryCarrier;
export type CanvasAudioApplyTask = CanvasAudioTask & CanvasSummaryCarrier;

export function getGenerationCount(count: string) {
    return Math.max(1, Math.min(15, Math.floor(Math.abs(Number(count)) || 1)));
}

export function parseCanvasTaskTime(value: unknown) {
    if (typeof value === "number") return value > 100000000000 ? value : value * 1000;
    if (typeof value !== "string" || !value.trim()) return 0;
    const numeric = Number(value);
    if (Number.isFinite(numeric)) return numeric > 100000000000 ? numeric : numeric * 1000;
    const parsed = Date.parse(value);
    return Number.isFinite(parsed) ? parsed : 0;
}

export function buildGenerationConfig(config: AiConfig, node: CanvasNodeData | undefined, mode: CanvasNodeGenerationMode): AiConfig {
    if (node) return buildNodeConfig(config, node, mode);
    const defaultModel = mode === "image" ? config.imageModel : mode === "video" ? config.videoModel : mode === "audio" ? config.audioModel : config.textModel;
    const merged: AiConfig = {
        ...config,
        model: defaultModel || (mode === "audio" ? defaultConfig.audioModel : config.model || defaultConfig.model),
        activeChannelId: mode === "image" ? config.imageChannelId : mode === "video" ? config.videoChannelId : mode === "text" ? config.textChannelId : config.audioChannelId || config.activeChannelId,
        ...(mode === "video" ? { size: config.videoSize || config.size } : {}),
        count: String((mode === "image" ? config.canvasImageCount || config.count : config.count) || defaultConfig.count),
    };
    if (mode === "image" || mode === "video") return resolvedMediaConfig(merged, mode);
    return merged;
}

export function canvasUsesWorkflowProvider(config: AiConfig) {
    return isWorkflowProviderProtocol(catalogModelProtocol(config, config.model, channelIdForActiveModel(config)));
}

export function canvasVideoTaskId(metadata?: CanvasNodeMetadata) {
    return metadata?.taskId || "";
}

export function canvasVideoTaskFromMetadata(metadata?: CanvasNodeMetadata): VideoResponse {
    return {
        id: metadata?.taskId || "",
        model: metadata?.model,
        status: metadata?.status,
        progress: metadata?.progress,
    };
}

function uniqueUrls(urls: string[]) {
    return [...new Set(urls.map((url) => url.trim()).filter(Boolean))];
}

function taskMediaKind(task: CanvasSummaryCarrier): "image" | "video" | "audio" {
    const mediaType = task.outputs?.find((output) => output.mediaType)?.mediaType;
    if (mediaType === "image" || mediaType === "video" || mediaType === "audio") return mediaType;
    if ("imageStorage" in task && task.imageStorage) return "image";
    if ("providerRequestId" in task || "draft" in task || "videoSeconds" in task) return "video";
    return "audio";
}

export function canvasTaskMedia(task: CanvasSummaryCarrier, kind: "image" | "video" | "audio") {
    const summary = mediaFromGenerationTask({ outputs: task.outputs, resultJson: task.resultJson, text: task.text }, kind);
    const fallbackUrls = kind === "image" ? (task.imageStorage || []).map((image) => image?.url || "") : [];
    return {
        urls: uniqueUrls(summary.urls.length ? summary.urls : fallbackUrls),
        media: summary.media,
        storageKey: summary.storageKey,
        mimeType: summary.mimeType,
        bytes: summary.bytes,
        width: summary.width,
        height: summary.height,
        durationMs: summary.durationMs,
        text: summary.text,
    };
}

export function canvasTaskHasMedia(task: CanvasSummaryCarrier, kind: "image" | "video" | "audio") {
    const media = canvasTaskMedia(task, kind);
    return Boolean(media.urls.length || media.storageKey);
}

export function canvasTaskMediaURL(task: CanvasSummaryCarrier) {
    return canvasTaskMedia(task, taskMediaKind(task)).urls[0] || "";
}

export function canvasStoredTaskCompleted(task: CanvasSummaryCarrier & { status?: string }) {
    return canvasTaskHasMedia(task, taskMediaKind(task)) || generationTaskCompletedStatus(task.status);
}

export function canvasNodeHasDurableGenerationResult(metadata?: CanvasNodeMetadata) {
    return Boolean((metadata?.content?.trim() || metadata?.storageKey?.trim()) && metadata?.assetId?.trim());
}

