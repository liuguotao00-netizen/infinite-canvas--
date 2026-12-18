import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/lib/asset-generation";
import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/lib/catalog-capability";
import { generationTaskErrorMessage } from "@/lib/workbench-error";
import { isWorkflowProviderProtocol, workflowProviderFromProtocol } from "@/lib/model-channel";
import { resolvedMediaConfig } from "@/lib/media-settings";
import { comfyOutputStorageKey, submitWorkflowTask, workflowMediaSource, type WorkflowGenerationTask } from "@/services/api/workflow-generation";
import type { CanvasAudioTask } from "@/services/api/audio";
import { generationMediaItem, mediaFromGenerationTask, stringifyGenerationResultJson, type GenerationTask } from "@/services/api/generation-task";
import type { CanvasImageTask } from "@/services/api/image";
import type { VideoResponse } from "@/services/api/video";
import { consumeGenerationTaskNode, materializeImageOutputs } from "@/services/generation-task-assets";
import type { MaterializeOutput, MaterializeTask } from "@/services/generation-task-materializer";
import { downloadRemoteMedia, uploadMediaFile } from "@/services/file-storage";
import type { UploadedImage } from "@/services/image-storage";
import { catalogModelProtocol, channelIdForActiveModel, defaultConfig, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";
import type { Dispatch, SetStateAction } from "react";

import { buildNodeConfig } from "./components/canvas-node-prompt-config";
import type { CanvasNodeGenerationMode } from "./components/canvas-node-prompt-panel";
import { NODE_DEFAULT_SIZE } from "./constants";
import { recordCommittedMediaVersion } from "@/lib/canvas/canvas-media-versions";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/types/canvas";
import {
    applyCanvasGenerationTaskNodeEffect,
    canvasGenerationEffectKey,
    isCanvasGenerationDurableAckError,
} from "@/services/canvas-generation-consumer";
import { generationEffectApplied } from "@/services/generation-consumer-dedupe";
import { fitNodeSize, nodeSizeFromRatio } from "./utils/canvas-node-size";
import { isCanvasImageNodeType, isPanoramaNodeType, PANORAMA_NODE_SIZE } from "./utils/canvas-panorama";

const VIDEO_NODE_MAX_WIDTH = 420;
const VIDEO_NODE_MAX_HEIGHT = 420;
const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;
const NODE_STATUS_ERROR = "error" as const;

export type CanvasTaskMediaSize = { mediaSize?: { content: string; width: number; height: number } };
export type CanvasNodeTaskRun = CanvasTaskMediaSize & {
    id: string;
    controller: AbortController;
    submission?: Promise<CanvasImageTask | CanvasAudioTask | VideoResponse>;
    task?: (CanvasImageTask | CanvasAudioTask | VideoResponse) & CanvasTaskMediaSize;
    backend?: CanvasNodeMetadata["taskBackend"];
    stopping?: boolean;
    preparing?: symbol;
    generation?: symbol;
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

type CanvasImageApplyTask = CanvasImageTask & CanvasTaskMediaSize & CanvasSummaryCarrier;
type CanvasVideoApplyTask = VideoResponse & CanvasTaskMediaSize & CanvasSummaryCarrier;
type CanvasAudioApplyTask = CanvasAudioTask & CanvasSummaryCarrier;

export function canvasTaskCompleted(status?: string) {
    return ["completed", "complete", "done", "succeeded", "success"].includes((status || "").toLowerCase());
}

export function canvasTaskFailed(status?: string) {
    return ["failed", "fail", "error", "cancelled", "canceled"].includes((status || "").toLowerCase());
}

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
        count: String((mode === "image" ? config.canvasImageCount || config.count : config.count) || defaultConfig.count),
    };
    if (mode === "image" || mode === "video") return resolvedMediaConfig(merged, mode);
    return merged;
}

export function canvasUsesWorkflowProvider(config: AiConfig) {
    return isWorkflowProviderProtocol(catalogModelProtocol(config, config.model, channelIdForActiveModel(config)));
}

export function canvasVideoTaskId(metadata?: CanvasNodeMetadata) {
    return metadata?.videoTaskId || "";
}

export function canvasVideoTaskFromMetadata(metadata?: CanvasNodeMetadata): VideoResponse {
    return {
        id: metadata?.videoTaskId || "",
        providerRequestId: metadata?.videoProviderRequestId,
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
    return canvasTaskHasMedia(task, taskMediaKind(task)) || canvasTaskCompleted(task.status);
}

export function canvasNodeHasDurableGenerationResult(metadata?: CanvasNodeMetadata) {
    return Boolean((metadata?.content?.trim() || metadata?.storageKey?.trim()) && metadata?.assetId?.trim());
}

function imageTaskURLs(task: CanvasImageApplyTask) {
    return canvasTaskMedia(task, "image").urls;
}

function imageTaskChildIds(nodeId: string, task: CanvasImageApplyTask) {
    return imageTaskURLs(task).map((_, index) => `${nodeId}-result-${index}`);
}

function imageFileAt(task: CanvasImageApplyTask, url: string, index: number) {
    const media = canvasTaskMedia(task, "image");
    const item = media.media[index];
    const stored = (url ? task.imageStorage?.find((image) => image?.url === url) : null) || task.imageStorage?.[index] || null;
    const output = task.outputs?.find((candidate) => candidate.outputIndex === index) || task.outputs?.[index];
    return {
        storageKey: item?.storageKey || output?.providerArtifactRef || stored?.storageKey || (index === 0 ? task.storageKey || "" : ""),
        mimeType: item?.mimeType || stored?.mimeType || (index === 0 ? task.mimeType : undefined),
        bytes: item?.bytes || stored?.bytes || (index === 0 ? task.bytes || 0 : 0),
        width: item?.width || stored?.width || (index === 0 ? task.width : undefined),
        height: item?.height || stored?.height || (index === 0 ? task.height : undefined),
    };
}

function videoTaskCompleted(task: CanvasVideoApplyTask) {
    return canvasTaskHasMedia(task, "video") || canvasTaskCompleted(task.status);
}

function parseCanvasVideoTaskSize(value: unknown, fallback: { width: number; height: number }) {
    const match = typeof value === "string" ? value.match(/^(\d+)x(\d+)$/) : null;
    return { width: match ? Number(match[1]) : fallback.width, height: match ? Number(match[2]) : fallback.height };
}

export function applyCanvasVideoTaskUpdate(nodes: CanvasNodeData[], nodeId: string, task: CanvasVideoApplyTask, config: AiConfig, startedAt: number, fallbackSize: { width: number; height: number }, clientTaskId?: string) {
    const target = nodes.find((node) => node.id === nodeId);
    if (!target || target.metadata?.status === "stopped" || (target.metadata?.status === "stopping" && !videoTaskCompleted(task)) || (clientTaskId && target.metadata?.clientTaskId !== clientTaskId)) return nodes;
    return nodes.map((node) => {
        if (node.id !== nodeId) return node;
        const media = canvasTaskMedia(task, "video");
        const progress = typeof task.progress === "number" ? Math.max(0, Math.min(100, task.progress)) : node.metadata?.progress || 0;
        const url = media.urls[0] || "";
        const hasMedia = Boolean(url || media.storageKey);
        const completed = canvasTaskCompleted(task.status) || hasMedia;
        const failed = canvasTaskFailed(task.status) || (completed && !hasMedia);
        const taskStartedAt = parseCanvasTaskTime(task.startedAt ?? task.createdAt) || startedAt;
        const draft = node.metadata?.taskBackend !== "workflow" && (task.draft ?? (node.metadata?.videoDraft === true && videoSupportsDraftFinalize(catalogVideoCapability(config, task.model || config.model, node.metadata?.channelId || config.videoChannelId))));
        const metadata: CanvasNodeMetadata = {
            ...node.metadata,
            status: failed ? NODE_STATUS_ERROR : completed ? NODE_STATUS_SUCCESS : NODE_STATUS_LOADING,
            errorDetails: failed ? generationTaskErrorMessage(task) || (completed ? "视频生成完成但没有返回视频地址" : "视频生成失败") : undefined,
            model: task.model || config.model,
            size: task.size || node.metadata?.size || config.size,
            seconds: task.videoSeconds || node.metadata?.seconds || config.videoSeconds,
            vquality: node.metadata?.vquality || config.vquality,
            mode: node.metadata?.mode || config.videoMode,
            negativePrompt: node.metadata?.negativePrompt || config.videoNegativePrompt,
            generateAudio: node.metadata?.generateAudio || config.videoGenerateAudio,
            characterOrientation: node.metadata?.characterOrientation || config.videoCharacterOrientation,
            watermark: node.metadata?.watermark || config.videoWatermark,
            startedAt: taskStartedAt,
            durationMs: Date.now() - taskStartedAt,
            progress,
            videoTaskId: task.id || node.metadata?.videoTaskId,
            videoProviderRequestId: task.providerRequestId || node.metadata?.videoProviderRequestId,
            videoDraft: draft,
            videoDraftMode: draft,
            videoDraftTaskId: draft ? task.id || node.metadata?.videoDraftTaskId : node.metadata?.videoDraftTaskId,
            videoDraftSourceTaskId: draft ? task.id || node.metadata?.videoDraftSourceTaskId : node.metadata?.videoDraftSourceTaskId,
            taskId: task.id || node.metadata?.taskId,
            assetId: task.outputs?.find((output) => output.materializedAssetId)?.materializedAssetId || node.metadata?.assetId,
        };
        if (!completed || !hasMedia) return { ...node, metadata };
        const taskSize = task.mediaSize?.content === url ? task.mediaSize : parseCanvasVideoTaskSize(task.size, fallbackSize);
        const videoSize = fitNodeSize(taskSize.width, taskSize.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
        return recordCommittedMediaVersion({
            ...node,
            width: videoSize.width,
            height: videoSize.height,
            position: { x: node.position.x + node.width / 2 - videoSize.width / 2, y: node.position.y + node.height / 2 - videoSize.height / 2 },
            metadata: {
                ...metadata,
                content: url,
                storageKey: media.storageKey || "",
                status: NODE_STATUS_SUCCESS,
                naturalWidth: taskSize.width,
                naturalHeight: taskSize.height,
                bytes: media.bytes || 0,
                mimeType: media.mimeType || "video/mp4",
                progress: 100,
            },
        });
    });
}

export function applyCanvasImageTaskUpdate(nodes: CanvasNodeData[], nodeId: string, task: CanvasImageApplyTask, startedAt: number, fallbackSize: { width: number; height: number }, clientTaskId?: string) {
    const target = nodes.find((node) => node.id === nodeId);
    if (!target || target.metadata?.status === "stopped" || (target.metadata?.status === "stopping" && !canvasTaskCompleted(task.status) && !canvasTaskHasMedia(task, "image") && task.status.toLowerCase() !== "failed") || (clientTaskId && target.metadata?.clientTaskId !== clientTaskId)) return nodes;
    if (target.metadata?.isBatchRoot && target.metadata.imageTaskId !== task.id) return nodes;
    const urls = imageTaskURLs(task);
    const updated = nodes.map((node) => {
        if (node.id !== nodeId) return node;
        const file = imageFileAt(task, urls[0] || "", 0);
        const progress = typeof task.progress === "number" ? Math.max(0, Math.min(100, task.progress)) : node.metadata?.progress || 0;
        const url = urls[0] || "";
        const hasMedia = Boolean(url || file.storageKey);
        const completed = canvasTaskCompleted(task.status) || hasMedia;
        const failed = canvasTaskFailed(task.status) || (completed && !hasMedia);
        const taskStartedAt = parseCanvasTaskTime(task.startedAt ?? task.createdAt) || startedAt;
        const metadata: CanvasNodeMetadata = {
            ...node.metadata,
            status: failed ? NODE_STATUS_ERROR : completed ? NODE_STATUS_SUCCESS : NODE_STATUS_LOADING,
            errorDetails: failed ? generationTaskErrorMessage(task) || "图片生成失败" : undefined,
            startedAt: taskStartedAt,
            durationMs: Date.now() - taskStartedAt,
            progress,
            imageTaskId: task.id || node.metadata?.imageTaskId,
            taskId: task.id || node.metadata?.taskId,
            assetId: task.outputs?.find((output) => output.materializedAssetId)?.materializedAssetId || node.metadata?.assetId,
        };
        if (!completed || !hasMedia) return { ...node, metadata };
        const isPanorama = isPanoramaNodeType(node.type);
        const requestedSize = nodeSizeFromRatio(node.metadata?.size || "", fallbackSize.width, fallbackSize.height);
        const mediaSize = !isPanorama && urls.length === 1 && !node.metadata?.isBatchRoot && !node.metadata?.batchRootId && task.mediaSize?.content === url ? task.mediaSize : undefined;
        const naturalWidth = mediaSize?.width || file.width || requestedSize?.width || fallbackSize.width || node.width;
        const naturalHeight = mediaSize?.height || file.height || requestedSize?.height || fallbackSize.height || node.height;
        const imageSize = isPanorama ? PANORAMA_NODE_SIZE : fitNodeSize(naturalWidth, naturalHeight, NODE_DEFAULT_SIZE[CanvasNodeType.Image].width, NODE_DEFAULT_SIZE[CanvasNodeType.Image].width);
        return recordCommittedMediaVersion({
            ...node,
            width: imageSize.width,
            height: imageSize.height,
            position: { x: node.position.x + node.width / 2 - imageSize.width / 2, y: node.position.y + node.height / 2 - imageSize.height / 2 },
            metadata: {
                ...metadata,
                content: url,
                storageKey: file.storageKey || "",
                status: NODE_STATUS_SUCCESS,
                naturalWidth: mediaSize?.width || file.width || naturalWidth,
                naturalHeight: mediaSize?.height || file.height || naturalHeight,
                bytes: file.bytes || 0,
                mimeType: file.mimeType,
                progress: 100,
                imageTaskResultId: task.id,
                panoramaProjection: isPanorama ? ("equirectangular" as const) : undefined,
            },
        });
    });
    const root = updated.find((node) => node.id === nodeId);
    if (!root) return updated;
    const batchRootId = task.source === "workflow" ? root.metadata?.batchRootId : undefined;
    if (batchRootId) {
        const batchRoot = updated.find((node) => node.id === batchRootId);
        if (!batchRoot) return updated;
        const resultPrefix = `${nodeId}-result-`;
        const extraIds = imageTaskChildIds(nodeId, task).slice(1);
        const taskChildIds = [nodeId, ...extraIds];
        const currentChildIds = (batchRoot.metadata?.batchChildIds || []).filter((id) => !id.startsWith(resultPrefix));
        const batchChildIds = currentChildIds.includes(nodeId)
            ? currentChildIds.flatMap((id) => id === nodeId ? taskChildIds : [id])
            : [...currentChildIds, ...taskChildIds];
        const targetNode: CanvasNodeData = {
            ...root,
            metadata: {
                ...root.metadata,
                isBatchRoot: undefined,
                batchChildIds: undefined,
                primaryImageId: undefined,
                imageBatchExpanded: undefined,
                batchRootId,
            },
        };
        const extraNodes = urls.slice(1).map((url, index): CanvasNodeData => {
            const file = imageFileAt(task, url, index + 1);
            const naturalWidth = file.width || root.metadata?.naturalWidth || root.width;
            const naturalHeight = file.height || root.metadata?.naturalHeight || root.height;
            const imageSize = isPanoramaNodeType(root.type) ? PANORAMA_NODE_SIZE : fitNodeSize(naturalWidth, naturalHeight, NODE_DEFAULT_SIZE[CanvasNodeType.Image].width, NODE_DEFAULT_SIZE[CanvasNodeType.Image].width);
            return {
                ...targetNode,
                id: extraIds[index],
                width: imageSize.width,
                height: imageSize.height,
                metadata: {
                    ...targetNode.metadata,
                    content: url,
                    storageKey: file.storageKey || "",
                    mimeType: file.mimeType,
                    bytes: file.bytes || 0,
                    naturalWidth,
                    naturalHeight,
                    status: NODE_STATUS_SUCCESS,
                    progress: 100,
                    imageTaskId: undefined,
                    imageTaskResultId: task.id,
                },
            };
        });
        const childIndex = new Map(batchChildIds.map((id, index) => [id, index]));
        const flatNodes = updated
            .flatMap((node): CanvasNodeData[] => {
                if (node.id === nodeId) return [targetNode, ...extraNodes];
                return node.id.startsWith(resultPrefix) ? [] : [node];
            })
            .map((node) => {
                const index = childIndex.get(node.id);
                if (index === undefined || node.metadata?.batchRootId !== batchRootId) return node;
                return {
                    ...node,
                    position: {
                        x: batchRoot.position.x + batchRoot.width + 120 + (index % 2) * (fallbackSize.width + 36),
                        y: batchRoot.position.y + Math.floor(index / 2) * (fallbackSize.height + 36),
                    },
                };
            });
        const flatNodeById = new Map(flatNodes.map((node) => [node.id, node]));
        let primaryImageId = batchChildIds.includes(batchRoot.metadata?.primaryImageId || "") ? batchRoot.metadata?.primaryImageId : batchChildIds[0];
        let primaryNode = primaryImageId ? flatNodeById.get(primaryImageId) : undefined;
        if ([NODE_STATUS_ERROR, "stopping", "stopped"].includes(primaryNode?.metadata?.status || "") && !primaryNode?.metadata?.content) {
            const children = batchChildIds.flatMap((id) => {
                const child = flatNodeById.get(id);
                return child ? [child] : [];
            });
            const replacement = children.find((node) => Boolean(node.metadata?.content)) || children.find((node) => node.metadata?.status === NODE_STATUS_LOADING);
            if (replacement) {
                primaryNode = replacement;
                primaryImageId = replacement.id;
            }
        }
        return flatNodes.map((node) => {
            if (node.id !== batchRootId) return node;
            if (node.metadata?.clientTaskId && node.metadata.imageTaskId === node.metadata.clientTaskId && [NODE_STATUS_LOADING, "stopping"].includes(node.metadata.status || "")) return { ...node, metadata: { ...node.metadata, batchChildIds } };
            const primary = primaryNode?.metadata;
            return {
                ...node,
                ...(primaryNode?.metadata?.content ? { width: primaryNode.width, height: primaryNode.height } : {}),
                metadata: {
                    ...node.metadata,
                    isBatchRoot: true,
                    batchChildIds,
                    primaryImageId,
                    imageBatchExpanded: node.metadata?.imageBatchExpanded ?? true,
                    status: primary?.status || node.metadata?.status,
                    errorDetails: primary?.errorDetails,
                    startedAt: primary?.startedAt,
                    durationMs: primary?.durationMs,
                    progress: primary?.progress,
                    content: primary?.content,
                    storageKey: primary?.storageKey || "",
                    mimeType: primary?.mimeType,
                    bytes: primary?.bytes || 0,
                    naturalWidth: primary?.naturalWidth,
                    naturalHeight: primary?.naturalHeight,
                    panoramaProjection: primary?.panoramaProjection,
                    imageTaskId: primary?.taskBackend === "workflow" ? undefined : primary?.imageTaskId,
                    taskBackend: primary?.taskBackend,
                    imageTaskResultId: primary?.imageTaskResultId,
                },
            };
        });
    }
    if (urls.length < 2) return updated;
    const supportsMultiOutput = task.source === "workflow"
        ? isCanvasImageNodeType(root.type)
        : root.type === CanvasNodeType.Image;
    if (!supportsMultiOutput) return updated;
    const childIds = imageTaskChildIds(nodeId, task);
    const childNodes = urls.map((url, index): CanvasNodeData => {
        const id = childIds[index];
        const file = imageFileAt(task, url, index);
        return {
            ...root,
            id,
            position: {
                x: root.position.x + root.width + 120 + (index % 2) * (root.width + 36),
                y: root.position.y + Math.floor(index / 2) * (root.height + 36),
            },
            metadata: {
                ...root.metadata,
                content: url,
                status: NODE_STATUS_SUCCESS,
                progress: 100,
                storageKey: file.storageKey || "",
                mimeType: file.mimeType || (index === 0 ? task.mimeType : undefined),
                bytes: file.bytes || 0,
                naturalWidth: file.width || root.metadata?.naturalWidth,
                naturalHeight: file.height || root.metadata?.naturalHeight,
                imageTaskId: undefined,
                imageTaskResultId: task.id,
                isBatchRoot: undefined,
                batchChildIds: undefined,
                primaryImageId: undefined,
                imageBatchExpanded: undefined,
                batchRootId: nodeId,
            },
        };
    });
    return [
        ...updated.filter((node) => !childIds.includes(node.id)).map((node) => {
            if (node.id === nodeId) return { ...node, metadata: { ...node.metadata, isBatchRoot: true, batchChildIds: childIds, primaryImageId: childIds[0], imageBatchExpanded: true, count: urls.length } };
            if (node.metadata?.batchRootId === nodeId) return { ...node, metadata: { ...node.metadata, batchRootId: undefined } };
            return node;
        }),
        ...childNodes,
    ];
}

export function applyCanvasImageTaskConnections(connections: CanvasConnection[], nodeId: string, task: CanvasImageApplyTask, batchRootId?: string) {
    if (task.source === "workflow" && batchRootId) {
        const resultPrefix = `${nodeId}-result-`;
        const childIds = [nodeId, ...imageTaskChildIds(nodeId, task).slice(1)];
        const childIdSet = new Set(childIds);
        const next = connections.filter((connection) => {
            if (connection.fromNodeId === nodeId && connection.toNodeId.startsWith(resultPrefix)) return false;
            return connection.fromNodeId !== batchRootId || !connection.toNodeId.startsWith(resultPrefix) || childIdSet.has(connection.toNodeId);
        });
        const existing = new Set(next.map((connection) => `${connection.fromNodeId}:${connection.toNodeId}`));
        return [...next, ...childIds.flatMap((childId): CanvasConnection[] => existing.has(`${batchRootId}:${childId}`) ? [] : [{ id: `${batchRootId}-connection-${childId}`, fromNodeId: batchRootId, toNodeId: childId }])];
    }
    if (task.source !== "workflow" && imageTaskURLs(task).length < 2) return connections;
    const childIds = imageTaskChildIds(nodeId, task);
    if (childIds.length < 2) return connections;
    const existing = new Set(connections.map((connection) => `${connection.fromNodeId}:${connection.toNodeId}`));
    return [...connections, ...childIds.flatMap((childId): CanvasConnection[] => existing.has(`${nodeId}:${childId}`) ? [] : [{ id: `${nodeId}-connection-${childId}`, fromNodeId: nodeId, toNodeId: childId }])];
}

export function applyCanvasAudioTaskUpdate(nodes: CanvasNodeData[], nodeId: string, task: CanvasAudioApplyTask, startedAt: number, clientTaskId?: string) {
    const target = nodes.find((node) => node.id === nodeId);
    const media = canvasTaskMedia(task, "audio");
    const hasMedia = Boolean(media.urls.length || media.storageKey);
    if (!target || target.metadata?.status === "stopped" || (target.metadata?.status === "stopping" && !canvasTaskCompleted(task.status) && !hasMedia) || (clientTaskId && target.metadata?.clientTaskId !== clientTaskId)) return nodes;
    return nodes.map((node) => {
        if (node.id !== nodeId) return node;
        const progress = typeof task.progress === "number" ? Math.max(0, Math.min(100, task.progress)) : node.metadata?.progress || 0;
        const url = media.urls[0] || "";
        const completed = canvasTaskCompleted(task.status) || hasMedia;
        const failed = canvasTaskFailed(task.status) || (completed && !hasMedia);
        const taskStartedAt = parseCanvasTaskTime(task.startedAt ?? task.createdAt) || startedAt;
        const metadata: CanvasNodeMetadata = {
            ...node.metadata,
            status: failed ? NODE_STATUS_ERROR : completed ? NODE_STATUS_SUCCESS : NODE_STATUS_LOADING,
            errorDetails: failed ? generationTaskErrorMessage(task) || "音频生成失败" : undefined,
            startedAt: taskStartedAt,
            durationMs: Date.now() - taskStartedAt,
            progress,
            audioTaskId: task.id || node.metadata?.audioTaskId,
            taskId: task.id || node.metadata?.taskId,
            assetId: task.outputs?.find((output) => output.materializedAssetId)?.materializedAssetId || node.metadata?.assetId,
        };
        if (!completed || !hasMedia) return { ...node, metadata };
        return recordCommittedMediaVersion({
            ...node,
            metadata: {
                ...metadata,
                content: url,
                storageKey: media.storageKey || "",
                status: NODE_STATUS_SUCCESS,
                bytes: media.bytes || 0,
                mimeType: media.mimeType || "audio/mpeg",
                progress: 100,
                audioTaskResultId: task.id,
            },
        });
    });
}

function generationNodeMetadata(generation: AssetGenerationInfo | undefined) {
    if (!generation) return {};
    return {
        model: generation.model,
        size: generation.size,
        quality: generation.quality,
        imageResolution: generation.imageResolution,
        vquality: generation.vquality,
        seconds: generation.videoSeconds,
        generateAudio: generation.generateAudio === undefined ? undefined : String(generation.generateAudio),
        watermark: generation.watermark === undefined ? undefined : String(generation.watermark),
        count: generation.count,
        durationMs: generation.durationMs,
    };
}

function materializeTaskFromCanvas(task: CanvasSummaryCarrier & { id: string }, kind: "image" | "video" | "audio", generation?: AssetGenerationInfo): MaterializeTask {
    const media = canvasTaskMedia(task, kind);
    const outputs: MaterializeOutput[] = media.media.map((item, index) => {
        const stamped = task.outputs?.find((output) => output.outputIndex === index);
        return {
            outputIndex: index,
            mediaType: item.mediaType || kind,
            providerArtifactRef: item.storageKey || stamped?.providerArtifactRef,
            storageKey: item.storageKey,
            materializedAssetId: stamped?.materializedAssetId,
            mimeType: item.mimeType,
            bytes: item.bytes,
            width: item.width,
            height: item.height,
            url: media.urls[index],
        };
    });
    const mergedGeneration = sanitizeAssetGenerationInfo(generation) ?? sanitizeAssetGenerationInfo(task.generation);
    return { id: task.id, status: "succeeded", prompt: task.prompt, resultJson: task.resultJson, outputs, ...(mergedGeneration ? { generation: mergedGeneration } : {}) };
}

export function shouldReportGenerationTaskPersistError(error: unknown) {
    return !isCanvasGenerationDurableAckError(error);
}

export async function applyGenerationTaskResultToNodes<T extends CanvasSummaryCarrier & { id: string; status?: string }>(input: {
    nodeId: string;
    canvasId: string;
    task: T;
    kind: "image" | "video" | "audio";
    generation?: AssetGenerationInfo;
    signal?: AbortSignal;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    connectionsRef: { current: CanvasConnection[] };
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    commitNodes: (nodes: CanvasNodeData[], task: T) => CanvasNodeData[];
    commitConnections?: (connections: CanvasConnection[], task: T) => CanvasConnection[];
    onError?: (error: unknown) => void;
}): Promise<"applied" | "failed" | "aborted"> {
    if (!canvasTaskHasMedia(input.task, input.kind) || !input.task.id) {
        return "applied";
    }
    let committed = false;
    try {
        await consumeGenerationTaskNode(materializeTaskFromCanvas(input.task, input.kind, input.generation), input.nodeId, 0, async ({ task: done, output, signal }) => {
            const outputs = (done.outputs?.length ? done.outputs : [output]).map((item) => ({ ...item }));
            const imageStorage = input.kind === "image"
                ? outputs.map((item, index) => {
                    const previous = input.task.imageStorage?.[index];
                    return {
                        url: item.url || previous?.url || "",
                        storageKey: item.storageKey || previous?.storageKey || "",
                        width: item.width || previous?.width || (index === 0 ? input.task.width : 0) || 0,
                        height: item.height || previous?.height || (index === 0 ? input.task.height : 0) || 0,
                        bytes: item.bytes || previous?.bytes || 0,
                        mimeType: item.mimeType || previous?.mimeType || "image/png",
                    };
                })
                : input.task.imageStorage;
            const effectKey = canvasGenerationEffectKey(done.id, input.nodeId);
            const existing = input.nodesRef.current.find((node) => node.id === input.nodeId);
            if (existing && generationEffectApplied(existing.metadata || {}, effectKey) && (existing.metadata?.content || existing.metadata?.storageKey)) {
                committed = true;
                return;
            }
            const readyTask = {
                ...input.task,
                outputs,
                storageKey: output.storageKey || input.task.storageKey,
                ...(input.kind === "image" ? { imageStorage } : {}),
            };
            const previousNodes = input.nodesRef.current;
            const appliedNodes = input.commitNodes(previousNodes, readyTask);
            const previousConnections = input.connectionsRef.current;
            const connections = input.commitConnections?.(previousConnections, readyTask);
            await applyCanvasGenerationTaskNodeEffect({
                projectId: input.canvasId,
                nodeId: input.nodeId,
                task: done,
                output,
                effectKey,
                signal,
                nodesRef: input.nodesRef,
                setNodes: input.setNodes,
                previousNodes,
                appliedNodes,
                previousConnections: connections ? previousConnections : undefined,
                connections,
                setConnections: input.setConnections,
            });
            committed = true;
        }, { signal: input.signal });
        return "applied";
    } catch (error) {
        if (input.signal?.aborted || (error instanceof DOMException && error.name === "AbortError")) return "aborted";
        if (input.onError) {
            input.onError(error);
            return "failed";
        }
        throw error;
    }
}

export async function submitCanvasWorkflowTask(config: AiConfig, mode: "image" | "video" | "audio", prompt: string, images: ReferenceImage[], videos: ReferenceVideo[], audios: ReferenceAudio[], nodeId: string, projectId: string, clientTaskId: string, onServerTask?: () => void, signal?: AbortSignal) {
    const token = useUserStore.getState().token;
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const channelId = channelIdForActiveModel(config);
    const modelKey = config.model.trim();
    const provider = workflowProviderFromProtocol(catalogModelProtocol(config, modelKey, channelId));
    const mediaProvider = provider === "comfyui" || provider === "runninghub" ? provider : undefined;
    const [referenceImages, referenceVideos, referenceAudios] = await Promise.all([
        Promise.all(images.map((image) => workflowMediaSource(image.dataUrl, mediaProvider))),
        Promise.all(videos.map((video) => workflowMediaSource(video.url, mediaProvider))),
        Promise.all(audios.map((audio) => workflowMediaSource(audio.url, mediaProvider))),
    ]);
    if (useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    signal?.throwIfAborted();
    onServerTask?.();
    const task = await submitWorkflowTask(token, {
        channelId,
        modelKey,
        config,
        surface: "canvas",
        expectedCapability: mode,
        prompt,
        systemPrompt: config.systemPrompt,
        referenceImages,
        referenceVideos,
        referenceAudios,
        size: config.size,
        quality: config.quality,
        count: mode === "image" ? 1 : undefined,
        videoSeconds: config.videoSeconds,
        vquality: config.vquality,
        videoGenerateAudio: config.videoGenerateAudio === "true",
        videoWatermark: config.videoWatermark === "true",
        audioVoice: config.audioVoice,
        audioFormat: config.audioFormat,
        audioSpeed: Number(config.audioSpeed) || 1,
        audioInstructions: config.audioInstructions,
        source: "canvas", sourceId: projectId, nodeId, clientTaskId,
    });
    if (useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    return task;
}

export async function workflowImageTask(task: WorkflowGenerationTask, token = useUserStore.getState().token, generation?: AssetGenerationInfo): Promise<CanvasImageTask> {
    if (!token || useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    const normalizedGeneration = sanitizeAssetGenerationInfo(generation);
    const images = task.status === "succeeded" ? await materializeImageOutputs({
        taskId: task.id,
        token,
        ...(normalizedGeneration ? { generation: normalizedGeneration } : {}),
        outputs: (task.urls || []).map((url, outputIndex) => {
            const storageKey = comfyOutputStorageKey(url);
            return { outputIndex, providerArtifactRef: storageKey || undefined, storageKey: storageKey || undefined, url };
        }),
    }) : [];
    if (useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    return {
        id: task.id,
        source: "workflow",
        status: task.status === "succeeded" ? "completed" : task.status,
        progress: task.progress,
        url: images[0]?.url,
        imageStorage: images,
        storageKey: images[0]?.storageKey,
        width: images[0]?.width,
        height: images[0]?.height,
        mimeType: images[0]?.mimeType,
        bytes: images[0]?.bytes,
        resultJson: images.length
            ? stringifyGenerationResultJson({ mode: "image", media: images.map((image) => generationMediaItem("image", image)) })
            : undefined,
        outputs: images.map((image, outputIndex) => ({
            outputIndex,
            mediaType: "image" as const,
            providerArtifactRef: image.storageKey,
            materializedAssetId: image.assetId,
        })),
        ...(normalizedGeneration ? { generation: normalizedGeneration } : {}),
        error: task.error ? { message: task.error } : undefined,
    };
}

export async function workflowVideoTask(task: WorkflowGenerationTask, token = useUserStore.getState().token): Promise<VideoResponse> {
    if (!token || useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    const sourceUrl = task.status === "succeeded" ? task.urls?.[0] || "" : "";
    const storageKey = comfyOutputStorageKey(sourceUrl);
    const video = sourceUrl && !storageKey ? await uploadMediaFile(await downloadRemoteMedia(sourceUrl), "workflow-video", undefined, token) : null;
    if (useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    const url = video?.url || sourceUrl;
    const key = video?.storageKey || storageKey;
    const media = key || url ? [generationMediaItem("video", { storageKey: key, url })] : [];
    if (url && media[0] && !media[0].dataUrl) media[0] = { ...media[0], dataUrl: url };
    return {
        id: task.id,
        status: task.status === "succeeded" ? "completed" : task.status,
        progress: task.progress,
        url,
        storageKey: key,
        resultJson: media.length ? stringifyGenerationResultJson({ mode: "video", media }) : undefined,
        outputs: key ? [{ outputIndex: 0, mediaType: "video", providerArtifactRef: key }] : undefined,
        error: task.error ? { message: task.error } : undefined,
    };
}

export async function workflowAudioTask(task: WorkflowGenerationTask, token = useUserStore.getState().token): Promise<CanvasAudioTask> {
    if (!token || useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    const sourceUrl = task.status === "succeeded" ? task.urls?.[0] || "" : "";
    const storageKey = comfyOutputStorageKey(sourceUrl);
    const audio = sourceUrl && !storageKey ? await uploadMediaFile(await downloadRemoteMedia(sourceUrl), "workflow-audio", undefined, token) : null;
    if (useUserStore.getState().token !== token) throw new Error("登录状态已变化");
    const url = audio?.url || sourceUrl;
    const key = audio?.storageKey || storageKey;
    const media = key || url ? [generationMediaItem("audio", { storageKey: key, url, mimeType: audio?.mimeType || "audio/mpeg", bytes: audio?.bytes || 0 })] : [];
    if (url && media[0] && !media[0].dataUrl) media[0] = { ...media[0], dataUrl: url };
    return {
        id: task.id,
        status: task.status === "succeeded" ? "completed" : task.status,
        progress: task.progress,
        url,
        storageKey: key,
        mimeType: audio?.mimeType || "audio/mpeg",
        bytes: audio?.bytes || 0,
        resultJson: media.length ? stringifyGenerationResultJson({ mode: "audio", media }) : undefined,
        outputs: key ? [{ outputIndex: 0, mediaType: "audio", providerArtifactRef: key }] : undefined,
        error: task.error ? { message: task.error } : undefined,
    };
}
