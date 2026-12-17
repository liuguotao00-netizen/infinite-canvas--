import { nanoid } from "nanoid";

import { metadataFromConfig, missingNodeGenerationSpec } from "@/lib/canvas/generation-contract";
import { generationFromConfig, withGenerationDuration, type AssetGenerationInfo } from "@/lib/asset-generation";
import { IMAGE_MASK_EDIT_PROMPT_PREFIX } from "@/lib/image-reference-prompt";
import { imageLayerDecomposition } from "@/lib/catalog-capability";
import { catalogImageProfile } from "@/lib/model-image-capability";
import { regionMaskDataUrl } from "@/lib/canvas/canvas-image-layer-region";
import { createCanvasImageTask, type CanvasImageTask } from "@/services/api/image";
import { resolveImageUrl } from "@/services/image-storage";
import type { AiConfig } from "@/stores/use-config-store";
import type { ReferenceImage } from "@/types/image";

import type { CanvasImageMaskEditPayload } from "./components/canvas-node-mask-edit-dialog";
import type { CanvasImageAngleParams } from "./components/canvas-node-angle-dialog";
import { NODE_DEFAULT_SIZE } from "./constants";
import {
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    applyGenerationTaskResultToNodes,
    buildGenerationConfig,
    canvasTaskHasMedia,
    getGenerationCount,
    parseCanvasTaskTime,
    submitCanvasWorkflowTask,
    workflowImageTask,
} from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./use-canvas-generation-executor";
import { CanvasNodeType, type CanvasConnection, type CanvasImageGenerationType, type CanvasNodeData, type CanvasNodeMetadata } from "./types";
import { nodeSizeFromRatio } from "./utils/canvas-node-size";
import { canvasNodePrompt } from "./utils/canvas-resource-references";
import { buildPanoramaPrompt, isCanvasImageNodeType, isPanoramaNodeType, PANORAMA_IMAGE_SIZE } from "./utils/canvas-panorama";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;
const NODE_STATUS_ERROR = "error" as const;

function referenceUrl(image: ReferenceImage) {
    return image.storageKey || image.url || (!image.dataUrl.startsWith("data:") ? image.dataUrl : undefined);
}

export function buildImageGenerationMetadata(type: CanvasImageGenerationType, config: AiConfig, count: number, references: ReferenceImage[]): CanvasNodeMetadata {
    return {
        generationType: type,
        model: config.model,
        channelId: config.imageChannelId || config.activeChannelId,
        size: config.size,
        quality: config.quality,
        imageOutputFormat: config.imageOutputFormat || "",
        count,
        references: references.map(referenceUrl).filter((url): url is string => Boolean(url)),
    };
}

export function findRetrySourceNode(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const queue = connections.filter((connection) => connection.toNodeId === nodeId).map((connection) => connection.fromNodeId);
    const visited = new Set<string>();
    while (queue.length) {
        const id = queue.shift()!;
        if (visited.has(id)) continue;
        visited.add(id);
        const node = nodes.find((item) => item.id === id);
        if (node?.type === CanvasNodeType.Config) return node;
        connections.filter((connection) => connection.toNodeId === id).forEach((connection) => queue.push(connection.fromNodeId));
    }
    return null;
}

export function sourceNodeReferenceImages(node: CanvasNodeData | null) {
    if (!node || !isCanvasImageNodeType(node.type) || !node.metadata?.content) return [];
    return [{
        id: node.id,
        name: `image-${node.id}.png`,
        type: node.metadata.mimeType || "image/png",
        dataUrl: node.metadata.content,
        storageKey: node.metadata.storageKey,
    }];
}

export async function resolveMetadataReferences(metadata: CanvasNodeMetadata) {
    if (metadata.generationType !== "edit") return [];
    if (!metadata.references?.length) return null;
    const references = await Promise.all(
        metadata.references.map(async (url, index) => {
            const dataUrl = url.startsWith("image:") ? await resolveImageUrl(url, "") : url;
            return dataUrl ? { id: `${index}`, name: `reference-${index}.png`, type: "image/png", dataUrl, storageKey: url.startsWith("image:") ? url : undefined } : null;
        }),
    );
    return references.every(Boolean) ? (references as ReferenceImage[]) : null;
}

function buildAngleLabel(params: CanvasImageAngleParams) {
    const horizontal = params.horizontalAngle === 0 ? "正面视角" : params.horizontalAngle > 0 ? `向右旋转 ${params.horizontalAngle} 度` : `向左旋转 ${Math.abs(params.horizontalAngle)} 度`;
    const pitch = params.pitchAngle === 0 ? "水平视角" : params.pitchAngle > 0 ? `俯视 ${params.pitchAngle} 度` : `仰视 ${Math.abs(params.pitchAngle)} 度`;
    return `AI 多角度：${horizontal}，${pitch}，镜头距离 ${params.cameraDistance.toFixed(1)}，${params.wideAngle ? "广角" : "标准"}镜头`;
}

async function commitImageResult(host: CanvasGenerationHost, input: {
    nodeId: string;
    task: CanvasImageTask;
    startedAt: number;
    fallbackSize: { width: number; height: number };
    clientTaskId?: string;
    generation?: AssetGenerationInfo;
    active: () => boolean;
    mirrorId?: (nodes: CanvasNodeData[]) => string | undefined;
    batchRootId?: string;
    connect: boolean;
}) {
    if (!input.active()) return;
    await applyGenerationTaskResultToNodes({
        nodeId: input.nodeId,
        canvasId: host.projectId,
        task: input.task,
        kind: "image",
        generation: withGenerationDuration(input.generation, Date.now() - input.startedAt),
        commit: (ready) => {
            if (!input.active()) return;
            host.setNodes((prev) => {
                if (!input.active()) return prev;
                let next = applyCanvasImageTaskUpdate(prev, input.nodeId, ready, input.startedAt, input.fallbackSize, input.clientTaskId);
                const mirrorId = input.mirrorId?.(prev);
                if (mirrorId) next = applyCanvasImageTaskUpdate(next, mirrorId, ready, input.startedAt, input.fallbackSize);
                return next;
            });
            if (input.connect) host.setConnections((prev) => input.active() ? applyCanvasImageTaskConnections(prev, input.nodeId, ready, input.batchRootId) : prev);
        },
    });
}

export async function executeImageMaskEdit(host: CanvasGenerationHost, node: CanvasNodeData, payload: CanvasImageMaskEditPayload) {
    if (!node.metadata?.content) return;
    const specError = missingNodeGenerationSpec(node);
    if (specError) {
        host.message.error(specError);
        return;
    }
    const baseGenerationConfig = buildGenerationConfig(host.effectiveConfig, node, "image");
    const generationConfig = { ...baseGenerationConfig, model: payload.model || baseGenerationConfig.model, activeChannelId: payload.channelId || baseGenerationConfig.imageChannelId || baseGenerationConfig.activeChannelId, imageChannelId: payload.channelId || baseGenerationConfig.imageChannelId, count: "1" };
    if (!host.isAiConfigReady(generationConfig, generationConfig.model)) {
        host.openConfigDialog(true);
        return;
    }
    const userPrompt = payload.prompt.trim();
    const prompt = `${IMAGE_MASK_EDIT_PROMPT_PREFIX}${userPrompt}`;
    const childId = nanoid();
    const clientTaskId = `client_image_task_${nanoid()}`;
    const markedReference = { id: `${node.id}-marked`, name: `image-${node.id}-marked.png`, type: "image/png", dataUrl: payload.markedDataUrl };
    const generationMetadata = buildImageGenerationMetadata("edit", generationConfig, 1, [markedReference]);
    const childNode: CanvasNodeData = {
        id: childId,
        type: CanvasNodeType.Image,
        title: userPrompt.slice(0, 32) || "局部编辑结果",
        position: { x: node.position.x + node.width + 96, y: node.position.y },
        width: node.width,
        height: node.height,
        metadata: { prompt, status: NODE_STATUS_LOADING, startedAt: Date.now(), progress: 0, clientTaskId, imageTaskId: clientTaskId, ...generationMetadata },
    };
    host.setMaskEditNodeId(null);
    const runningRequest = Symbol();
    host.runningRequestRef.current = runningRequest;
    host.setRunningNodeId(childId);
    host.setNodes((prev) => [...prev, childNode]);
    host.setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
    host.setSelectedNodeIds(new Set([childId]));
    host.setSelectedConnectionId(null);
    host.setDialogNodeId(childId);
    try {
        const generation = generationFromConfig(generationConfig);
        const task = await host.submitNodeTask(childId, clientTaskId, (signal, onServerTask) => createCanvasImageTask(generationConfig, prompt, [markedReference], { signal, onServerTask, nodeId: childId, sourceId: host.projectId, clientTaskId, generation }));
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        await commitImageResult(host, {
            nodeId: childId,
            task,
            startedAt: childNode.metadata?.startedAt || Date.now(),
            generation,
            fallbackSize: { width: node.width, height: node.height },
            clientTaskId,
            active: () => host.isNodeTaskActive(childId, clientTaskId),
            connect: true,
        });
    } catch (error) {
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        const errorDetails = error instanceof Error ? error.message : "局部修改失败";
        host.message.error(errorDetails);
        host.setNodes((prev) => prev.map((item) => (item.id === childId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item)));
    } finally {
        if (host.runningRequestRef.current === runningRequest) host.setRunningNodeId(null);
    }
}

export async function executeImageAngle(host: CanvasGenerationHost, node: CanvasNodeData, params: CanvasImageAngleParams) {
    if (!node.metadata?.content) return;
    const specError = missingNodeGenerationSpec(node);
    if (specError) {
        host.message.error(specError);
        return;
    }
    const generationConfig = { ...buildGenerationConfig(host.effectiveConfig, node, "image"), count: "1" };
    if (!host.isAiConfigReady(generationConfig, generationConfig.model)) {
        host.openConfigDialog(true);
        return;
    }
    const childId = nanoid();
    const imageConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Image];
    const title = buildAngleLabel(params);
    const prompt = `基于参考图重新生成同一主体的新视角，保持主体、颜色、材质和画面风格一致，不要只做透视变形。${title}。`;
    const referenceImages = [{ id: node.id, name: `image-${node.id}.png`, type: node.metadata.mimeType || "image/png", dataUrl: node.metadata.content, storageKey: node.metadata.storageKey }];
    const generationMetadata = buildImageGenerationMetadata("edit", generationConfig, 1, referenceImages);
    const clientTaskId = `client_image_task_${nanoid()}`;
    const startedAt = Date.now();
    host.setAngleNodeId(null);
    const runningRequest = Symbol();
    host.runningRequestRef.current = runningRequest;
    host.setRunningNodeId(childId);
    host.setNodes((prev) => [
        ...prev,
        {
            id: childId,
            type: CanvasNodeType.Image,
            title,
            position: { x: node.position.x + node.width + 96, y: node.position.y },
            width: imageConfig.width,
            height: imageConfig.height,
            metadata: { prompt, status: NODE_STATUS_LOADING, clientTaskId, imageTaskId: clientTaskId, startedAt, progress: 0, ...generationMetadata },
        },
    ]);
    host.setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
    host.setSelectedNodeIds(new Set([childId]));
    host.setDialogNodeId(childId);
    try {
        const generation = generationFromConfig(generationConfig);
        const task = await host.submitNodeTask(childId, clientTaskId, (signal, onServerTask) => createCanvasImageTask(generationConfig, prompt, referenceImages, { signal, onServerTask, nodeId: childId, sourceId: host.projectId, clientTaskId, generation }));
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        await commitImageResult(host, {
            nodeId: childId,
            task,
            startedAt,
            generation,
            fallbackSize: { width: imageConfig.width, height: imageConfig.height },
            clientTaskId,
            active: () => host.isNodeTaskActive(childId, clientTaskId),
            connect: true,
        });
    } catch (error) {
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        const errorDetails = error instanceof Error ? error.message : "生成失败";
        host.setNodes((prev) => prev.map((item) => (item.id === childId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item)));
    } finally {
        if (host.runningRequestRef.current === runningRequest) host.setRunningNodeId(null);
    }
}

async function executePanoramaGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, generationStartedAt } = run;
    const panoramaSourcePrompt = prompt.trim();
    const sourceReference: ReferenceImage[] = sourceNode?.metadata?.content
        ? [{ id: sourceNode.id, name: `image-${sourceNode.id}.png`, type: sourceNode.metadata.mimeType || "image/png", dataUrl: sourceNode.metadata.content, storageKey: sourceNode.metadata.storageKey }]
        : [];
    const referenceImages = [...generationContext.referenceImages, ...sourceReference];
    const panoramaPrompt = buildPanoramaPrompt(effectivePrompt, referenceImages.length > 0);
    const panoramaGenerationConfig = { ...generationConfig, size: PANORAMA_IMAGE_SIZE };
    const count = getGenerationCount(panoramaGenerationConfig.count);
    const isEmptyPanoramaNode = !sourceNode?.metadata?.content;
    const panoramaNodeConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Panorama];
    const parentPosition = sourceNode?.position || { x: 0, y: 0 };
    const gap = 96;
    const rowGap = 36;
    const rootId = isEmptyPanoramaNode ? nodeId : nanoid();
    const childIds = count > 1 ? Array.from({ length: count }, () => nanoid()) : [];
    const targetIds = count > 1 ? childIds : [rootId];
    const targetTaskIds = Object.fromEntries(targetIds.map((id) => [id, "client_image_task_" + nanoid()]));
    const primaryTargetId = targetIds[0];
    run.pendingChildIds.push(...(isEmptyPanoramaNode ? childIds : [rootId, ...childIds]));
    const rootNode: CanvasNodeData = {
        id: rootId,
        type: CanvasNodeType.Panorama,
        title: sourceNode?.title || "全景图",
        position: {
            x: isEmptyPanoramaNode ? parentPosition.x : parentPosition.x + panoramaNodeConfig.width + gap,
            y: parentPosition.y + panoramaNodeConfig.height / 2 - panoramaNodeConfig.height / 2,
        },
        width: isEmptyPanoramaNode ? sourceNode?.width || panoramaNodeConfig.width : panoramaNodeConfig.width,
        height: isEmptyPanoramaNode ? sourceNode?.height || panoramaNodeConfig.height : panoramaNodeConfig.height,
        metadata: {
            ...buildImageGenerationMetadata(referenceImages.length ? "edit" : "generation", panoramaGenerationConfig, count, referenceImages),
            taskBackend: workflowRun ? "workflow" : undefined,
            prompt: panoramaSourcePrompt,
            panoramaSourcePrompt,
            panoramaFinalPrompt: panoramaPrompt,
            panoramaProjection: undefined,
            status: NODE_STATUS_LOADING,
            startedAt: generationStartedAt,
            progress: 0,
            clientTaskId: count > 1 ? undefined : targetTaskIds[rootId],
            imageTaskId: workflowRun && count > 1 ? undefined : primaryTargetId ? targetTaskIds[primaryTargetId] : undefined,
            primaryImageId: count > 1 ? primaryTargetId : undefined,
            isBatchRoot: count > 1,
            batchChildIds: count > 1 ? childIds : undefined,
            batchUsesReferenceImages: referenceImages.length > 0,
            imageBatchExpanded: count > 1 ? true : undefined,
        },
    };
    const childNodes: CanvasNodeData[] = childIds.map((id, index) => ({
        id,
        type: CanvasNodeType.Panorama,
        title: sourceNode?.title || "全景图",
        position: {
            x: rootNode.position.x + rootNode.width + 120 + (index % 2) * (panoramaNodeConfig.width + 36),
            y: rootNode.position.y + Math.floor(index / 2) * (panoramaNodeConfig.height + rowGap),
        },
        width: panoramaNodeConfig.width,
        height: panoramaNodeConfig.height,
        metadata: {
            ...buildImageGenerationMetadata(referenceImages.length ? "edit" : "generation", panoramaGenerationConfig, count, referenceImages),
            taskBackend: workflowRun ? "workflow" : undefined,
            prompt: panoramaSourcePrompt,
            panoramaSourcePrompt,
            panoramaFinalPrompt: panoramaPrompt,
            panoramaProjection: undefined,
            status: NODE_STATUS_LOADING,
            startedAt: generationStartedAt,
            progress: 0,
            clientTaskId: targetTaskIds[id], imageTaskId: targetTaskIds[id],
            batchRootId: count > 1 ? rootId : undefined,
        },
    }));
    const batchConnections = [...(isEmptyPanoramaNode ? [] : [{ id: nanoid(), fromNodeId: nodeId, toNodeId: rootId }]), ...childIds.map((childId) => ({ id: nanoid(), fromNodeId: rootId, toNodeId: childId }))];
    host.setNodes((prev) => [
        ...prev.map((node) =>
            node.id === nodeId
                ? isEmptyPanoramaNode
                    ? { ...node, position: rootNode.position, width: rootNode.width, height: rootNode.height, title: rootNode.title, metadata: { ...node.metadata, ...rootNode.metadata, errorDetails: undefined } }
                    : { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS, errorDetails: undefined } }
                : node,
        ),
        ...(isEmptyPanoramaNode ? [] : [rootNode]),
        ...childNodes,
    ]);
    host.setConnections((prev) => [...prev, ...batchConnections]);
    host.setSelectedNodeIds(new Set([nodeId]));
    host.setSelectedConnectionId(null);
    host.setDialogNodeId(nodeId);
    const taskResults = await Promise.all(targetIds.map(async (targetId) => {
        try {
            const generation = generationFromConfig(panoramaGenerationConfig, Date.now() - generationStartedAt);
            const task = await host.submitNodeTask(targetId, targetTaskIds[targetId], async (signal, onServerTask) => workflowRun
                ? await workflowImageTask(await submitCanvasWorkflowTask(panoramaGenerationConfig, "image", panoramaPrompt, referenceImages, [], [], targetId, host.projectId, targetTaskIds[targetId], () => onServerTask("workflow"), signal), undefined, generation)
                : await createCanvasImageTask({ ...panoramaGenerationConfig, count: "1", quality: panoramaGenerationConfig.quality === "auto" ? "medium" : panoramaGenerationConfig.quality }, panoramaPrompt, referenceImages, { signal, onServerTask, nodeId: targetId, sourceId: host.projectId, clientTaskId: targetTaskIds[targetId], generation }));
            if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return true;
            if (canvasTaskHasMedia(task, "image")) {
                await commitImageResult(host, {
                    nodeId: targetId,
                    task,
                    startedAt: generationStartedAt,
                    generation,
                    fallbackSize: { width: panoramaNodeConfig.width, height: panoramaNodeConfig.height },
                    clientTaskId: targetTaskIds[targetId],
                    active: () => host.isNodeTaskActive(targetId, targetTaskIds[targetId]),
                    batchRootId: count > 1 ? rootId : undefined,
                    connect: task.source === "workflow",
                    mirrorId: (nodes) => {
                        const root = nodes.find((item) => item.id === rootId);
                        return task.source !== "workflow" && targetId !== rootId && root?.metadata?.primaryImageId === targetId ? rootId : undefined;
                    },
                });
                return true;
            }
            host.setNodes((prev) => {
                if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return prev;
                const root = prev.find((item) => item.id === rootId);
                return prev.map((item) => {
                    if (item.id !== targetId && item.id !== rootId) return item;
                    if (item.id === rootId && (targetId === rootId || !root?.metadata?.primaryImageId)) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, imageTaskId: task.id, imageTaskResultId: undefined, primaryImageId: targetId, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, progress: task.progress || 0, errorDetails: undefined } };
                    }
                    if (item.id === targetId) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, imageTaskId: task.id, imageTaskResultId: undefined, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, progress: task.progress || 0, errorDetails: undefined } };
                    }
                    return item;
                });
            });
            return true;
        } catch (error) {
            if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return true;
            const errorDetails = error instanceof Error ? error.message : "全景图生成失败";
            host.setNodes((prev) => workflowRun
                ? applyCanvasImageTaskUpdate(prev, targetId, { id: targetTaskIds[targetId], source: "workflow", status: "failed", error: { message: errorDetails } }, generationStartedAt, { width: panoramaNodeConfig.width, height: panoramaNodeConfig.height })
                : prev.map((item) => (item.id === targetId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item)));
            return false;
        }
    }));
    const hasSuccess = taskResults.some(Boolean);
    const hasFailure = taskResults.some((result) => !result);
    if (hasFailure) host.message.error(hasSuccess ? "部分全景图任务创建失败" : "全部全景图任务创建失败");
    host.setNodes((prev) => prev.map((item) => item.id === rootId && !hasSuccess ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails: "全部全景图任务创建失败" } } : item));
}

async function executeImageBatch(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, requestPrompt, generationStartedAt, overwriteExisting, runningRequest } = run;
    const count = !workflowRun && imageLayerDecomposition(catalogImageProfile(generationConfig, generationConfig.model, generationConfig.imageChannelId)) ? 1 : getGenerationCount(generationConfig.count);
    const isConfigNode = sourceNode?.type === CanvasNodeType.Config;
    const isImageNode = sourceNode?.type === CanvasNodeType.Image;
    const isEmptyImageNode = isImageNode && (overwriteExisting || !sourceNode?.metadata?.content);
    const batchRoot = overwriteExisting && sourceNode?.metadata?.batchRootId ? host.nodesRef.current.find((node) => node.id === sourceNode.metadata?.batchRootId && node.metadata?.isBatchRoot) : undefined;
    const createBatchRoot = count > 1 && !batchRoot;
    const sourceReference = isImageNode && sourceNode?.metadata?.content && !overwriteExisting
        ? [{ id: sourceNode.id, name: `image-${sourceNode.id}.png`, type: sourceNode.metadata.mimeType || "image/png", dataUrl: sourceNode.metadata.content, storageKey: sourceNode.metadata.storageKey }]
        : [];
    const regionMask = sourceNode?.metadata?.regionBBox
        ? [{ id: `${sourceNode.id}-mask`, name: "mask.png", type: "image/png", dataUrl: regionMaskDataUrl(sourceNode.metadata.regionBBox, sourceNode.metadata.naturalWidth || 1024, sourceNode.metadata.naturalHeight || 1024), role: "mask" as const }]
        : [];
    const referenceImages = [...generationContext.referenceImages, ...sourceReference, ...regionMask];
    const generationType = referenceImages.length ? ("edit" as const) : ("generation" as const);
    const generationMetadata = { ...buildImageGenerationMetadata(generationType, generationConfig, count, referenceImages), retryWithCurrentImageInputs: true };
    const parentConfig = NODE_DEFAULT_SIZE[isConfigNode ? CanvasNodeType.Config : isImageNode ? CanvasNodeType.Image : CanvasNodeType.Text];
    const imageConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Image];
    const imageSize = nodeSizeFromRatio(generationConfig.size, imageConfig.width, imageConfig.height) || imageConfig;
    const parentPosition = sourceNode?.position || { x: 0, y: 0 };
    const gap = 96;
    const rowGap = 36;
    const rootId = isEmptyImageNode ? nodeId : nanoid();
    const displayRootId = batchRoot?.id || rootId;
    const childIds = Array.from({ length: createBatchRoot ? count : batchRoot ? count - 1 : 0 }, () => nanoid());
    const targetIds = createBatchRoot ? childIds : [rootId, ...childIds];
    const targetTaskIds = Object.fromEntries(targetIds.map((id) => [id, `client_image_task_${nanoid()}`]));
    const primaryTargetId = targetIds[0];
    run.pendingChildIds.push(...(isEmptyImageNode ? childIds : [rootId, ...childIds]));
    const rootNode: CanvasNodeData = {
        id: rootId,
        type: CanvasNodeType.Image,
        title: effectivePrompt.slice(0, 32) || "Generated Image",
        position: {
            x: isEmptyImageNode ? parentPosition.x : parentPosition.x + parentConfig.width + gap,
            y: parentPosition.y + parentConfig.height / 2 - imageSize.height / 2,
        },
        width: isEmptyImageNode ? sourceNode?.width || imageSize.width : imageSize.width,
        height: isEmptyImageNode ? sourceNode?.height || imageSize.height : imageSize.height,
        metadata: {
            prompt: effectivePrompt,
            cameraControl: sourceNode?.metadata?.cameraControl,
            status: NODE_STATUS_LOADING,
            startedAt: generationStartedAt,
            progress: 0,
            clientTaskId: createBatchRoot ? undefined : targetTaskIds[rootId],
            imageTaskId: workflowRun && createBatchRoot ? undefined : primaryTargetId ? targetTaskIds[primaryTargetId] : undefined,
            primaryImageId: createBatchRoot ? primaryTargetId : undefined,
            isBatchRoot: createBatchRoot,
            batchChildIds: createBatchRoot ? childIds : undefined,
            ...(batchRoot ? { batchRootId: batchRoot.id } : {}),
            batchUsesReferenceImages: referenceImages.length > 0,
            ...generationMetadata,
            ...metadataFromConfig("image", effectivePrompt, generationConfig, sourceNode?.metadata?.extra),
            taskBackend: workflowRun ? "workflow" : undefined,
            imageBatchExpanded: createBatchRoot ? true : undefined,
        },
    };
    const childNodes: CanvasNodeData[] = childIds.map((id) => ({
        id,
        type: CanvasNodeType.Image,
        title: effectivePrompt.slice(0, 32) || "Generated Image",
        position: { x: 0, y: 0 },
        width: imageSize.width,
        height: imageSize.height,
        metadata: { prompt: effectivePrompt, cameraControl: sourceNode?.metadata?.cameraControl, status: NODE_STATUS_LOADING, startedAt: generationStartedAt, progress: 0, clientTaskId: targetTaskIds[id], imageTaskId: targetTaskIds[id], batchRootId: batchRoot?.id || (createBatchRoot ? rootId : undefined), ...generationMetadata, ...metadataFromConfig("image", effectivePrompt, generationConfig, sourceNode?.metadata?.extra), taskBackend: workflowRun ? "workflow" : undefined },
    }));
    const batchConnections = [...(isEmptyImageNode ? [] : [{ id: nanoid(), fromNodeId: nodeId, toNodeId: rootId }]), ...childIds.map((childId) => ({ id: nanoid(), fromNodeId: displayRootId, toNodeId: childId }))];
    if (overwriteExisting && createBatchRoot) {
        if (host.historyCommitTimerRef.current) clearTimeout(host.historyCommitTimerRef.current);
        host.nodeTaskRunsRef.current.set(rootId, { id: "", controller: new AbortController(), generation: runningRequest });
        host.nodesRef.current = host.nodesRef.current.map((node) => node.id === rootId ? { ...node, metadata: { ...node.metadata, isBatchRoot: true } } : node);
    }
    host.setNodes((prev) => [
        ...prev.map((node) =>
            node.id === batchRoot?.id && (childIds.length || node.metadata?.primaryImageId === nodeId)
                ? {
                    ...node,
                    metadata: {
                        ...node.metadata,
                        batchChildIds: [...(node.metadata?.batchChildIds || []), ...childIds],
                        ...(node.metadata?.primaryImageId === nodeId && !(node.metadata.clientTaskId && node.metadata.imageTaskId === node.metadata.clientTaskId && [NODE_STATUS_LOADING, "stopping"].includes(node.metadata.status || "")) ? {
                            content: undefined, storageKey: "", status: NODE_STATUS_LOADING,
                            errorDetails: undefined, clientTaskId: undefined,
                            imageTaskId: workflowRun ? undefined : targetTaskIds[nodeId],
                            imageTaskResultId: undefined, taskBackend: workflowRun ? "workflow" : undefined,
                            startedAt: generationStartedAt, durationMs: undefined, progress: 0,
                        } : {}),
                    },
                }
                : node.id === nodeId
                    ? isConfigNode
                        ? { ...node, metadata: { ...node.metadata, prompt: effectivePrompt, status: NODE_STATUS_LOADING, startedAt: generationStartedAt, durationMs: undefined, errorDetails: undefined } }
                        : isEmptyImageNode
                            ? {
                                ...node,
                                position: overwriteExisting ? node.position : rootNode.position,
                                width: overwriteExisting ? node.width : rootNode.width,
                                height: overwriteExisting ? node.height : rootNode.height,
                                title: rootNode.title,
                                metadata: { ...node.metadata, ...rootNode.metadata, ...(overwriteExisting ? { content: undefined, storageKey: "", imageTaskResultId: undefined, taskBackend: undefined, durationMs: undefined } : {}), errorDetails: undefined },
                            }
                            : isImageNode
                                ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS, errorDetails: undefined } }
                                : { ...node, type: CanvasNodeType.Text, title: prompt.slice(0, 32) || "Prompt", width: parentConfig.width, height: parentConfig.height, metadata: { ...node.metadata, content: prompt, prompt, status: NODE_STATUS_SUCCESS, fontSize: 14, errorDetails: undefined } }
                    : node,
        ),
        ...(isEmptyImageNode ? [] : [rootNode]),
        ...childNodes.map((child, index) => {
            const parent = prev.find((node) => node.id === (batchRoot?.id || (overwriteExisting ? rootId : "")));
            const slot = (batchRoot ? parent?.metadata?.batchChildIds?.length || 0 : 0) + index;
            return parent ? { ...child, position: { x: parent.position.x + parent.width + 120 + (slot % 2) * (imageSize.width + 36), y: parent.position.y + Math.floor(slot / 2) * (imageSize.height + rowGap) } } : { ...child, position: { x: rootNode.position.x + rootNode.width + 120 + (index % 2) * (imageSize.width + 36), y: rootNode.position.y + Math.floor(index / 2) * (imageSize.height + rowGap) } };
        }),
    ] as CanvasNodeData[]);
    host.setConnections((prev) => [...prev, ...batchConnections]);
    host.setSelectedNodeIds(new Set([nodeId]));
    host.setSelectedConnectionId(null);
    host.setDialogNodeId(nodeId);
    const taskResults = await Promise.all(targetIds.map(async (targetId) => {
        try {
            const generation = generationFromConfig(generationConfig, Date.now() - generationStartedAt);
            const task = await host.submitNodeTask(targetId, targetTaskIds[targetId], async (signal, onServerTask) => workflowRun
                ? await workflowImageTask(await submitCanvasWorkflowTask(generationConfig, "image", requestPrompt, referenceImages, [], [], targetId, host.projectId, targetTaskIds[targetId], () => onServerTask("workflow"), signal), undefined, generation)
                : await createCanvasImageTask({ ...generationConfig, count: "1" }, requestPrompt, referenceImages, { signal, onServerTask, nodeId: targetId, sourceId: host.projectId, clientTaskId: targetTaskIds[targetId], mask: regionMask[0], generation }), overwriteExisting && targetId === nodeId ? runningRequest : undefined);
            if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return true;
            if (canvasTaskHasMedia(task, "image")) {
                await commitImageResult(host, {
                    nodeId: targetId,
                    task,
                    startedAt: generationStartedAt,
                    generation,
                    fallbackSize: { width: imageSize.width, height: imageSize.height },
                    clientTaskId: targetTaskIds[targetId],
                    active: () => host.isNodeTaskActive(targetId, targetTaskIds[targetId]),
                    batchRootId: batchRoot?.id || (createBatchRoot ? rootId : undefined),
                    connect: true,
                    mirrorId: (nodes) => {
                        const root = nodes.find((item) => item.id === displayRootId);
                        return task.source !== "workflow" && targetId !== displayRootId && root?.metadata?.primaryImageId === targetId && (!batchRoot || root.metadata.imageTaskId === targetTaskIds[targetId]) ? displayRootId : undefined;
                    },
                });
                return true;
            }
            host.setNodes((prev) => {
                if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return prev;
                const root = prev.find((item) => item.id === displayRootId);
                return prev.map((item) => {
                    if (item.id !== targetId && item.id !== displayRootId) return item;
                    if (item.id === displayRootId && (targetId === displayRootId || !root?.metadata?.primaryImageId)) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, imageTaskId: task.id, imageTaskResultId: undefined, primaryImageId: targetId, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, progress: task.progress || 0, errorDetails: undefined } };
                    }
                    if (item.id === targetId) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, imageTaskId: task.id, imageTaskResultId: undefined, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, progress: task.progress || 0, errorDetails: undefined } };
                    }
                    return item;
                });
            });
            if (isConfigNode) host.setNodes((prev) => prev.map((item) => (item.id === nodeId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_SUCCESS, errorDetails: undefined } } : item)));
            return true;
        } catch (error) {
            if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return true;
            const errorDetails = error instanceof Error ? error.message : "生成失败";
            host.setNodes((prev) => workflowRun
                ? applyCanvasImageTaskUpdate(prev, targetId, { id: targetTaskIds[targetId], source: "workflow", status: "failed", error: { message: errorDetails } }, generationStartedAt, { width: imageSize.width, height: imageSize.height })
                : prev.map((item) => (item.id === targetId || (item.id === batchRoot?.id && item.metadata?.primaryImageId === targetId && item.metadata.imageTaskId === targetTaskIds[targetId]) ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item)));
            return false;
        }
    }));
    const hasSuccess = taskResults.some(Boolean);
    host.setNodes((prev) => prev.map((item) =>
        item.id === nodeId && isConfigNode
            ? { ...item, metadata: { ...item.metadata, status: hasSuccess ? NODE_STATUS_SUCCESS : NODE_STATUS_ERROR } }
            : item.id === rootId && !hasSuccess && (!targetTaskIds[rootId] || (item.metadata?.clientTaskId === targetTaskIds[rootId] && host.isNodeTaskActive(rootId, targetTaskIds[rootId])))
                ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR } }
                : item,
    ));
}

export async function executeImageGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    if (isPanoramaNodeType(run.sourceNode?.type)) {
        await executePanoramaGeneration(host, run);
        return;
    }
    await executeImageBatch(host, run);
}

export type CanvasImageRetryInput = {
    node: CanvasNodeData;
    retryTargetId: string;
    retryBatchRootId?: string;
    retryMirrorsRoot: boolean;
    retryImageTaskId: string;
    retryStartedAt: number;
    generationConfig: AiConfig;
    retryWorkflow: boolean;
    requestPrompt: string;
    prompt: string;
    isPanorama: boolean;
    useReferenceImages: boolean;
    retryImages: ReferenceImage[];
    generationType?: CanvasImageGenerationType;
    savedImageMetadata?: CanvasNodeMetadata;
    useCurrentImageInputs: boolean;
};

export async function executeImageRetry(host: CanvasGenerationHost, input: CanvasImageRetryInput) {
    const generation = generationFromConfig(input.generationConfig, Date.now() - input.retryStartedAt);
    const task = await host.submitNodeTask(input.retryTargetId, input.retryImageTaskId, async (signal, onServerTask) => input.retryWorkflow
        ? await workflowImageTask(await submitCanvasWorkflowTask(input.generationConfig, "image", input.requestPrompt, input.useReferenceImages ? input.retryImages : [], [], [], input.retryTargetId, host.projectId, input.retryImageTaskId, () => onServerTask("workflow"), signal), undefined, generation)
        : await createCanvasImageTask({ ...input.generationConfig, quality: input.isPanorama && input.generationConfig.quality === "auto" ? "medium" : input.generationConfig.quality }, input.requestPrompt, input.useReferenceImages ? input.retryImages : [], { signal, onServerTask, nodeId: input.node.id, sourceId: host.projectId, clientTaskId: input.retryImageTaskId, generation }));
    if (!host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId)) return;
    const generationMetadata = input.generationType && input.savedImageMetadata
        ? { generationType: input.generationType, model: input.generationConfig.model, channelId: input.generationConfig.imageChannelId || input.generationConfig.activeChannelId, size: input.generationConfig.size, quality: input.generationConfig.quality, count: input.savedImageMetadata.count || 1, references: input.savedImageMetadata.references }
        : buildImageGenerationMetadata(input.useReferenceImages ? "edit" : "generation", input.generationConfig, input.useCurrentImageInputs ? input.savedImageMetadata?.count || 1 : 1, input.retryImages);
    const hasResult = input.retryWorkflow || canvasTaskHasMedia(task, "image");
    if (!hasResult) {
        host.setNodes((prev) => {
            if (!host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId)) return prev;
            return prev.map((item) => item.id === input.retryTargetId ? {
                ...item,
                type: isPanoramaNodeType(item.type) ? CanvasNodeType.Panorama : CanvasNodeType.Image,
                metadata: {
                    ...item.metadata,
                    ...(isPanoramaNodeType(item.type) ? { composerContent: item.metadata?.panoramaSourcePrompt || canvasNodePrompt(item), panoramaSourcePrompt: item.metadata?.panoramaSourcePrompt || canvasNodePrompt(item), panoramaFinalPrompt: input.prompt, panoramaProjection: undefined } : { composerContent: input.prompt }),
                    ...generationMetadata,
                    imageTaskId: task.id,
                    imageTaskResultId: undefined,
                    startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || input.retryStartedAt,
                    progress: task.progress || 0,
                    errorDetails: undefined,
                },
            } : item);
        });
        return;
    }
    await applyGenerationTaskResultToNodes({
        nodeId: input.retryTargetId,
        canvasId: host.projectId,
        task,
        kind: "image",
        generation: withGenerationDuration(generation, Date.now() - input.retryStartedAt),
        commit: (ready) => {
            if (!host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId)) return;
            host.setNodes((prev) => {
                if (!host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId)) return prev;
                let next = prev.map((item) => item.id === input.retryTargetId ? {
                    ...item,
                    type: isPanoramaNodeType(item.type) ? CanvasNodeType.Panorama : CanvasNodeType.Image,
                    metadata: {
                        ...item.metadata,
                        ...(isPanoramaNodeType(item.type) ? { composerContent: item.metadata?.panoramaSourcePrompt || canvasNodePrompt(item), panoramaSourcePrompt: item.metadata?.panoramaSourcePrompt || canvasNodePrompt(item), panoramaFinalPrompt: input.prompt, panoramaProjection: undefined } : { composerContent: input.prompt }),
                        ...generationMetadata,
                        imageTaskId: ready.id,
                        imageTaskResultId: undefined,
                        startedAt: parseCanvasTaskTime(ready.startedAt ?? ready.createdAt) || input.retryStartedAt,
                        progress: ready.progress || 0,
                        errorDetails: undefined,
                    },
                } : item);
                next = applyCanvasImageTaskUpdate(next, input.retryTargetId, ready, input.retryStartedAt, { width: input.node.width, height: input.node.height }, input.retryImageTaskId);
                if (input.retryMirrorsRoot && input.retryBatchRootId && ready.source !== "workflow" && canvasTaskHasMedia(ready, "image")) {
                    next = applyCanvasImageTaskUpdate(next, input.retryBatchRootId, ready, input.retryStartedAt, { width: input.node.width, height: input.node.height });
                }
                return next;
            });
            host.setConnections((prev) => host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId) ? applyCanvasImageTaskConnections(prev, input.retryTargetId, ready, input.retryBatchRootId) : prev);
        },
    });
}
