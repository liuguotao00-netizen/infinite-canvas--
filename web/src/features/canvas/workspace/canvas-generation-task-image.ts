


import { generationFailure, generationPrompt } from "../generation/domain/batch";
import { generationTaskErrorMessage } from "@/shared/lib/workbench-error";



















import { fitNodeSize, IMAGE_NODE_MAX_SIZE, imageNodeSizeFromRatio } from "./utils/canvas-node-size";
import { recordCommittedMediaVersion, restoreMediaFromCurrentVersion, restoreReplacedMedia, type CanvasReplacedMediaSnapshot } from "@/features/canvas/lib/canvas-media-versions";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";



import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import { isCanvasImageNodeType, isPanoramaNodeType, PANORAMA_NODE_SIZE } from "./utils/canvas-panorama";



const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;
const NODE_STATUS_ERROR = "error" as const;

import { canvasTaskMedia, canvasTaskHasMedia, parseCanvasTaskTime, type CanvasImageApplyTask } from "./canvas-generation-task-types";
import { setCanvasNodeTaskProgressWithMirror } from "./[id]/hooks/use-canvas-generation-store";

function mirroredBatchRootId(nodes: readonly CanvasNodeData[], target: CanvasNodeData): string | undefined {
    const batchRootId = target.metadata?.batchRootId;
    if (!batchRootId) return undefined;
    const root = nodes.find((item) => item.id === batchRootId && item.metadata?.isBatchRoot);
    if (!root || root.metadata?.primaryImageId !== target.id) return undefined;
    if (root.metadata?.status !== NODE_STATUS_LOADING && root.metadata?.status !== "stopping") return undefined;
    return root.id;
}

/** 图片生成任务应用到画布节点：单图/多图结果展开、状态迁移与批量连接生成。 */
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

function imageAssetIdAt(task: CanvasImageApplyTask, index: number): string | undefined {
    const output = task.outputs?.find((candidate) => candidate.outputIndex === index) || task.outputs?.[index];
    return output?.materializedAssetId || undefined;
}


export function applyCanvasImageTaskUpdate(nodes: CanvasNodeData[], nodeId: string, task: CanvasImageApplyTask, startedAt: number, fallbackSize: { width: number; height: number }, clientTaskId?: string, previousMedia?: CanvasReplacedMediaSnapshot, projectId?: string): CanvasNodeData[] {
    const target = nodes.find((node) => node.id === nodeId);
    if (!target || target.metadata?.status === "stopped" || (target.metadata?.status === "stopping" && !generationTaskCompletedStatus(task.status) && !canvasTaskHasMedia(task, "image") && !generationTaskFailedStatus(task.status)) || (clientTaskId && target.metadata?.clientTaskId !== clientTaskId)) return nodes;
    if (target.metadata?.isBatchRoot && target.metadata.taskId !== task.id) return nodes;
    const mirrorRootId = mirroredBatchRootId(nodes, target);
    const urls = imageTaskURLs(task);
    let nodeMutated = false;
    const updated = nodes.map((node) => {
        if (node.id !== nodeId) return node;
        const file = imageFileAt(task, urls[0] || "", 0);
        const rawProgress = typeof task.progress === "number" ? Math.max(0, Math.min(100, task.progress)) : undefined;
        const url = urls[0] || "";
        const hasMedia = Boolean(url || file.storageKey);
        const completed = generationTaskCompletedStatus(task.status) || hasMedia;
        const stopped = generationTaskStoppedStatus(task.status) && !hasMedia;
        const failed = generationTaskFailedStatus(task.status) || (completed && !hasMedia);
        const taskStartedAt = parseCanvasTaskTime(task.startedAt ?? task.createdAt) || startedAt;
        const nextStatus: CanvasNodeMetadata["status"] = stopped ? "stopped" : failed ? NODE_STATUS_ERROR : completed ? NODE_STATUS_SUCCESS : NODE_STATUS_LOADING;
        const nextTaskId = task.id || node.metadata?.taskId;
        const nextAssetId = imageAssetIdAt(task, 0)
            || (completed && hasMedia && !(url === node.metadata?.content && file.storageKey === node.metadata?.storageKey) ? undefined : node.metadata?.assetId);
        // 在途任务轮询仅同步纯内存进度（含镜像主卡），禁止回写 progress/durationMs 污染持久文档。
        if (!completed && !failed && !stopped) {
            if (projectId && rawProgress !== undefined) {
                setCanvasNodeTaskProgressWithMirror(projectId, nodeId, rawProgress, mirrorRootId);
            }
            const unchanged =
                node.metadata?.status === nextStatus &&
                node.metadata?.taskId === nextTaskId &&
                node.metadata?.outputIndex === 0 &&
                node.metadata?.assetId === nextAssetId &&
                node.metadata?.startedAt === taskStartedAt &&
                node.metadata?.errorDetails === undefined &&
                node.metadata?.generationFailure === undefined;
            if (unchanged) return node;
            nodeMutated = true;
            return {
                ...node,
                metadata: {
                    ...node.metadata,
                    status: nextStatus,
                    generationFailure: undefined,
                    errorDetails: undefined,
                    startedAt: taskStartedAt,
                    taskId: nextTaskId,
                    outputIndex: 0,
                    assetId: nextAssetId,
                },
            };
        }
        if (projectId) setCanvasNodeTaskProgressWithMirror(projectId, nodeId, null, mirrorRootId);
        nodeMutated = true;
        const metadata: CanvasNodeMetadata = {
            ...node.metadata,
            status: nextStatus,
            generationFailure: failed ? generationFailure(task.taskFacts || task.error, task.prompt || generationPrompt(node.metadata)) : undefined,
            errorDetails: failed ? generationTaskErrorMessage(task) || "图片生成失败" : undefined,
            startedAt: taskStartedAt,
            durationMs: Date.now() - taskStartedAt,
            taskId: nextTaskId,
            outputIndex: 0,
            assetId: nextAssetId,
        };
        if (!completed || !hasMedia) {
            if (failed || stopped) {
                const restored = restoreReplacedMedia(metadata, previousMedia) ?? restoreMediaFromCurrentVersion(metadata);
                if (restored && restored !== metadata) return { ...node, metadata: restored };
            }
            return { ...node, metadata };
        }
        const isPanorama = isPanoramaNodeType(node.type);
        const requestedSize = imageNodeSizeFromRatio(node.metadata?.size || "");
        const mediaSize = !isPanorama && urls.length === 1 && !node.metadata?.isBatchRoot && !node.metadata?.batchRootId && task.mediaSize?.content === url ? task.mediaSize : undefined;
        const actualWidth = mediaSize?.width || file.width;
        const actualHeight = mediaSize?.height || file.height;
        const naturalWidth = actualWidth || requestedSize?.width || fallbackSize.width || node.width;
        const naturalHeight = actualHeight || requestedSize?.height || fallbackSize.height || node.height;
        const imageSize = isPanorama ? PANORAMA_NODE_SIZE : fitNodeSize(naturalWidth, naturalHeight, IMAGE_NODE_MAX_SIZE.width, IMAGE_NODE_MAX_SIZE.height);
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
                naturalWidth: actualWidth || naturalWidth,
                naturalHeight: actualHeight || naturalHeight,
                bytes: file.bytes || 0,
                mimeType: file.mimeType,
                panoramaProjection: isPanorama ? ("equirectangular" as const) : undefined,
            },
        });
    });
    if (!nodeMutated && urls.length < 2) return nodes;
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
            const imageSize = isPanoramaNodeType(root.type) ? PANORAMA_NODE_SIZE : fitNodeSize(naturalWidth, naturalHeight, IMAGE_NODE_MAX_SIZE.width, IMAGE_NODE_MAX_SIZE.height);
            return {
                ...targetNode,
                id: extraIds[index],
                width: imageSize.width,
                height: imageSize.height,
                metadata: {
                    ...targetNode.metadata,
                    content: url,
                storageKey: file.storageKey || "",
                assetId: imageAssetIdAt(task, index + 1),
                mimeType: file.mimeType,
                bytes: file.bytes || 0,
                    naturalWidth,
                    naturalHeight,
                    status: NODE_STATUS_SUCCESS,
                    taskId: task.id,
                    outputIndex: index + 1,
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
            if (node.metadata?.clientTaskId && node.metadata.taskId === node.metadata.clientTaskId && [NODE_STATUS_LOADING, "stopping"].includes(node.metadata.status || "")) return { ...node, metadata: { ...node.metadata, batchChildIds } };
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
                    content: primary?.content,
                    storageKey: primary?.storageKey || "",
                    mimeType: primary?.mimeType,
                    bytes: primary?.bytes || 0,
                    assetId: primary?.assetId,
                    naturalWidth: primary?.naturalWidth,
                    naturalHeight: primary?.naturalHeight,
                    outputIndex: primary?.outputIndex ?? 0,
                    panoramaProjection: primary?.panoramaProjection,
                    taskId: primary?.taskBackend === "workflow" ? undefined : primary?.taskId,
                    taskBackend: primary?.taskBackend,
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
                storageKey: file.storageKey || "",
                assetId: imageAssetIdAt(task, index),
                mimeType: file.mimeType || (index === 0 ? task.mimeType : undefined),
                bytes: file.bytes || 0,
                naturalWidth: file.width || root.metadata?.naturalWidth,
                naturalHeight: file.height || root.metadata?.naturalHeight,
                taskId: task.id,
                outputIndex: index,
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

