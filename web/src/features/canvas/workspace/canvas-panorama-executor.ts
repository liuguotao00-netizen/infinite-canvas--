
import { generationFailure } from "../generation/domain/batch";
import { nanoid } from "nanoid";

import { createCanvasImageTask } from "@/shared/runtime-bridge";


import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import {
    applyCanvasImageTaskUpdate,
    canvasTaskHasMedia,
    getGenerationCount,
    parseCanvasTaskTime,
    submitCanvasWorkflowTask,
    workflowImageTask,
} from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./canvas-generation-executor-types";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { generationResultReferenceConnections } from "./utils/canvas-resource-references";
import { buildPanoramaPrompt, PANORAMA_IMAGE_SIZE } from "./utils/canvas-panorama";
import { NODE_STATUS_ERROR, NODE_STATUS_LOADING, NODE_STATUS_SUCCESS, buildImageGenerationMetadata, commitImageResult } from "./canvas-image-generation-shared";
import { setCanvasNodeTaskProgressWithMirror } from "./[id]/hooks/use-canvas-generation-store";

/** 全景图生成：按生成数量展开根节点与子节点，并统一提交每个目标节点的图片任务。 */
export async function executePanoramaGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, generationStartedAt } = run;
    const panoramaSourcePrompt = prompt.trim();
    const referenceImages = [...generationContext.referenceImages];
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
            clientTaskId: count > 1 ? undefined : targetTaskIds[rootId],
            taskId: workflowRun && count > 1 ? undefined : primaryTargetId ? targetTaskIds[primaryTargetId] : undefined,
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
            clientTaskId: targetTaskIds[id], taskId: targetTaskIds[id],
            batchRootId: count > 1 ? rootId : undefined,
        },
    }));
    const batchConnections = [...(isEmptyPanoramaNode ? [] : generationResultReferenceConnections(nodeId, rootId, host.nodesRef.current, host.connectionsRef.current, nanoid, { includeSource: referenceImages.some((image) => image.id === nodeId) })), ...childIds.map((childId) => ({ id: nanoid(), fromNodeId: rootId, toNodeId: childId }))];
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
                ? await workflowImageTask(await submitCanvasWorkflowTask(panoramaGenerationConfig, "image", panoramaPrompt, referenceImages, [], [], targetId, host.projectId, targetTaskIds[targetId], () => onServerTask("workflow"), signal), generation)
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
            if (typeof task.progress === "number") {
                const currentRoot = host.nodesRef.current.find((item) => item.id === rootId);
                const mirrorRootId =
                    targetId !== rootId &&
                    !workflowRun &&
                    currentRoot?.metadata?.primaryImageId === targetId &&
                    currentRoot.metadata.taskId === targetTaskIds[targetId]
                        ? rootId
                        : undefined;
                setCanvasNodeTaskProgressWithMirror(host.projectId, targetId, task.progress, mirrorRootId);
            }
            host.setNodes((prev) => {
                if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return prev;
                const root = prev.find((item) => item.id === rootId);
                return prev.map((item) => {
                    if (item.id !== targetId && item.id !== rootId) return item;
                    if (item.id === rootId && (targetId === rootId || (!workflowRun && root?.metadata?.primaryImageId === targetId && root.metadata.taskId === targetTaskIds[targetId]))) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, taskId: task.id, primaryImageId: targetId, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, errorDetails: undefined } };
                    }
                    if (item.id === targetId) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, taskId: task.id, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, errorDetails: undefined } };
                    }
                    return item;
                });
            });
            return true;
        } catch (error) {
            if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return true;
            const errorDetails = error instanceof Error ? error.message : "全景图生成失败";
            host.setNodes((prev) => workflowRun
                ? applyCanvasImageTaskUpdate(prev, targetId, { id: targetTaskIds[targetId], source: "workflow", status: "failed", error: { message: errorDetails } }, generationStartedAt, { width: panoramaNodeConfig.width, height: panoramaNodeConfig.height }, undefined, undefined, host.projectId)
                : prev.map((item) => (item.id === targetId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails, generationFailure: generationFailure(error, effectivePrompt) } } : item)));
            return false;
        }
    }));
    const hasSuccess = taskResults.some(Boolean);
    const hasFailure = taskResults.some((result) => !result);
    if (hasFailure) host.message.error(hasSuccess ? "部分全景图任务创建失败" : "全部全景图任务创建失败");
    host.setNodes((prev) => prev.map((item) => item.id === rootId && !hasSuccess ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails: "全部全景图任务创建失败" } } : item));
}

