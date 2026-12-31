import { generationFailure } from "../generation/domain/batch";
import { nanoid } from "nanoid";

import { metadataFromConfig } from "@/features/canvas/lib/generation-contract";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { imageLayerDecomposition } from "@/shared/lib/catalog-capability";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { createCanvasImageTask } from "@/shared/runtime-bridge";

import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { imageNodeSizeFromRatio } from "./utils/canvas-node-size";
import {
    applyCanvasImageTaskUpdate,
    canvasTaskHasMedia,
    getGenerationCount,
    parseCanvasTaskTime,
    submitCanvasWorkflowTask,
    workflowImageTask,
} from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./canvas-generation-executor-types";
import { mediaVersionFieldsBeforeReplace, restoreMediaFromCurrentVersion, restoreReplacedMedia, snapshotReplacedMedia } from "@/features/canvas/lib/canvas-media-versions";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildGenerationNodeTitle, manualNodeTitle } from "@/features/canvas/lib/canvas-generation-title";
import { resolveGenerationSpecExtrasForTarget } from "./canvas-generation-context";
import { generationResultReferenceConnections } from "./utils/canvas-resource-references";
import { NODE_STATUS_ERROR, NODE_STATUS_LOADING, NODE_STATUS_SUCCESS, buildImageGenerationMetadata, commitImageResult } from "./canvas-image-generation-shared";
import { setCanvasNodeTaskProgressWithMirror } from "./[id]/hooks/use-canvas-generation-store";

/** 图片批量生成：支持覆盖原节点、批量根节点展开、区域蒙版与工作流任务提交。 */
export async function executeImageBatch(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, requestPrompt, generationStartedAt, overwriteExisting, runningRequest } = run;
    const count = !workflowRun && imageLayerDecomposition(catalogImageProfile(generationConfig, generationConfig.model, generationConfig.imageChannelId)) ? 1 : getGenerationCount(generationConfig.count);
    const isConfigNode = sourceNode?.type === CanvasNodeType.Config;
    const isImageNode = sourceNode?.type === CanvasNodeType.Image;
    const sourceHasImage = Boolean(sourceNode?.metadata?.content || sourceNode?.metadata?.storageKey);
    const isEmptyImageNode = isImageNode && (overwriteExisting || !sourceHasImage);
    const batchRoot = overwriteExisting && sourceNode?.metadata?.batchRootId ? host.nodesRef.current.find((node) => node.id === sourceNode.metadata?.batchRootId && node.metadata?.isBatchRoot) : undefined;
    const batchRootMedia = batchRoot ? snapshotReplacedMedia(batchRoot) : undefined;
    const restoreTargetMedia = (targetId: string, metadata: NonNullable<CanvasNodeData["metadata"]>) => {
        const snapshot = targetId === nodeId ? run.replacedMedia : targetId === batchRoot?.id ? batchRootMedia : undefined;
        return restoreReplacedMedia(metadata, snapshot) ?? restoreMediaFromCurrentVersion(metadata) ?? metadata;
    };
    const createBatchRoot = count > 1 && !batchRoot;
    const rawPrompt = prompt.trim();
    const keptTitle = manualNodeTitle(sourceNode);
    const generatedTitle = buildGenerationNodeTitle(rawPrompt || effectivePrompt, "Generated Image");
    const contextMask = generationContext.mask || null;
    const referenceImages = [...generationContext.referenceImages];
    const generationType = referenceImages.length ? ("edit" as const) : ("generation" as const);
    const generationMetadata = { ...buildImageGenerationMetadata(generationType, generationConfig, count, referenceImages, contextMask || undefined), retryWithCurrentImageInputs: true,
        imageSizeSource: sourceNode?.metadata?.imageSizeSource === "user" ? "user" : referenceImages.length ? "reference" : "default",
        generationFailure: undefined,
    } as const;
    const parentConfig = NODE_DEFAULT_SIZE[isConfigNode ? CanvasNodeType.Config : isImageNode ? CanvasNodeType.Image : CanvasNodeType.Text];
    const imageConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Image];
    const imageSize = imageNodeSizeFromRatio(generationConfig.size) || imageConfig;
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
    const batchConnections = [...(isEmptyImageNode ? [] : generationResultReferenceConnections(nodeId, rootId, host.nodesRef.current, host.connectionsRef.current, nanoid, { includeSource: generationContext.referenceImages.some((image) => image.id === nodeId) })), ...childIds.map((childId) => ({ id: nanoid(), fromNodeId: displayRootId, toNodeId: childId }))];
    const nextConnectionsForSpec = [...host.connectionsRef.current, ...batchConnections];
    const rootSpecExtras = resolveGenerationSpecExtrasForTarget({
        mode: "image",
        targetNode: isEmptyImageNode ? sourceNode : undefined,
        targetNodeId: rootId,
        nodes: host.nodesRef.current,
        connections: nextConnectionsForSpec,
        preserveExistingSpec: isEmptyImageNode,
        rawPrompt,
    });
    const rootNode: CanvasNodeData = {
        id: rootId,
        type: CanvasNodeType.Image,
        title: generatedTitle,
        position: {
            x: isEmptyImageNode ? parentPosition.x : parentPosition.x + parentConfig.width + gap,
            y: parentPosition.y + parentConfig.height / 2 - imageSize.height / 2,
        },
        width: isEmptyImageNode ? sourceNode?.width || imageSize.width : imageSize.width,
        height: isEmptyImageNode ? sourceNode?.height || imageSize.height : imageSize.height,
        metadata: {
            prompt: rawPrompt,
            cameraControl: sourceNode?.metadata?.cameraControl,
            status: NODE_STATUS_LOADING,
            startedAt: generationStartedAt,
            clientTaskId: createBatchRoot ? undefined : targetTaskIds[rootId],
            taskId: workflowRun && createBatchRoot ? undefined : primaryTargetId ? targetTaskIds[primaryTargetId] : undefined,
            primaryImageId: createBatchRoot ? primaryTargetId : undefined,
            isBatchRoot: createBatchRoot,
            batchChildIds: createBatchRoot ? childIds : undefined,
            ...(batchRoot ? { batchRootId: batchRoot.id } : {}),
            batchUsesReferenceImages: referenceImages.length > 0,
            ...generationMetadata,
            ...metadataFromConfig("image", rawPrompt, generationConfig, rootSpecExtras),
            taskBackend: workflowRun ? "workflow" : undefined,
            imageBatchExpanded: createBatchRoot ? true : undefined,
        },
    };
    const childNodes: CanvasNodeData[] = childIds.map((id, index) => ({
        id,
        type: CanvasNodeType.Image,
        title: overwriteExisting && keptTitle ? `${keptTitle} · ${index + 1}` : generatedTitle,
        position: { x: 0, y: 0 },
        width: imageSize.width,
        height: imageSize.height,
        metadata: { prompt: rawPrompt, cameraControl: sourceNode?.metadata?.cameraControl, status: NODE_STATUS_LOADING, startedAt: generationStartedAt, clientTaskId: targetTaskIds[id], taskId: targetTaskIds[id], batchRootId: batchRoot?.id || (createBatchRoot ? rootId : undefined), ...generationMetadata, ...metadataFromConfig("image", rawPrompt, generationConfig, rootSpecExtras), taskBackend: workflowRun ? "workflow" : undefined },
    }));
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
                        ...(node.metadata?.primaryImageId === nodeId && !(node.metadata.clientTaskId && node.metadata.taskId === node.metadata.clientTaskId && [NODE_STATUS_LOADING, "stopping"].includes(node.metadata.status || "")) ? {
                            content: undefined, storageKey: "", assetId: undefined, status: NODE_STATUS_LOADING,
                            errorDetails: undefined, clientTaskId: undefined,
                            taskId: workflowRun ? undefined : targetTaskIds[nodeId],
                            taskBackend: workflowRun ? "workflow" : undefined,
                            startedAt: generationStartedAt, durationMs: undefined,
                        } : {}),
                    },
                }
                : node.id === nodeId
                    ? isConfigNode
                        ? { ...node, metadata: { ...node.metadata, prompt: rawPrompt, status: NODE_STATUS_LOADING, startedAt: generationStartedAt, durationMs: undefined, errorDetails: undefined, generationFailure: undefined } }
                        : isEmptyImageNode
                            ? {
                                ...node,
                                position: overwriteExisting ? node.position : rootNode.position,
                                width: overwriteExisting ? node.width : rootNode.width,
                                height: overwriteExisting ? node.height : rootNode.height,
                                title: overwriteExisting ? (keptTitle ?? node.title) : rootNode.title,
                                metadata: { ...node.metadata, ...rootNode.metadata, ...(overwriteExisting ? { ...mediaVersionFieldsBeforeReplace(node), content: undefined, storageKey: "", assetId: undefined, taskId: undefined, taskBackend: undefined, durationMs: undefined } : {}), ...(Boolean(keptTitle) || node.metadata?.manualTitle ? { manualTitle: true } : {}), errorDetails: undefined },
                            }
                            : isImageNode
                                ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS, errorDetails: undefined, generationFailure: undefined } }
                                : { ...node, type: CanvasNodeType.Text, title: prompt.slice(0, 32) || "Prompt", width: parentConfig.width, height: parentConfig.height, metadata: { ...node.metadata, content: prompt, richText: undefined, prompt, status: NODE_STATUS_SUCCESS, fontSize: 14, errorDetails: undefined } }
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
                ? await workflowImageTask(await submitCanvasWorkflowTask(generationConfig, "image", requestPrompt, referenceImages, [], [], targetId, host.projectId, targetTaskIds[targetId], () => onServerTask("workflow"), signal), generation)
                : await createCanvasImageTask({ ...generationConfig, count: "1" }, requestPrompt, referenceImages, { signal, onServerTask, nodeId: targetId, sourceId: host.projectId, clientTaskId: targetTaskIds[targetId], mask: contextMask || undefined, generation }), overwriteExisting && targetId === nodeId ? runningRequest : undefined);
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
                        return task.source !== "workflow" && targetId !== displayRootId && root?.metadata?.primaryImageId === targetId && (!batchRoot || root.metadata.taskId === targetTaskIds[targetId]) ? displayRootId : undefined;
                    },
                });
                return true;
            }
            if (typeof task.progress === "number") {
                const currentRoot = host.nodesRef.current.find((item) => item.id === displayRootId);
                const mirrorRootId =
                    targetId !== displayRootId &&
                    !workflowRun &&
                    currentRoot?.metadata?.primaryImageId === targetId &&
                    currentRoot.metadata.taskId === targetTaskIds[targetId]
                        ? displayRootId
                        : undefined;
                setCanvasNodeTaskProgressWithMirror(host.projectId, targetId, task.progress, mirrorRootId);
            }
            host.setNodes((prev) => {
                if (!host.isNodeTaskActive(targetId, targetTaskIds[targetId])) return prev;
                const root = prev.find((item) => item.id === displayRootId);
                return prev.map((item) => {
                    if (item.id !== targetId && item.id !== displayRootId) return item;
                    if (item.id === displayRootId && (targetId === displayRootId || (!workflowRun && root?.metadata?.primaryImageId === targetId && root.metadata.taskId === targetTaskIds[targetId]))) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, taskId: task.id, primaryImageId: targetId, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, errorDetails: undefined } };
                    }
                    if (item.id === targetId) {
                        return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, taskId: task.id, startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || generationStartedAt, errorDetails: undefined } };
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
                ? applyCanvasImageTaskUpdate(prev, targetId, { id: targetTaskIds[targetId], source: "workflow", status: "failed", error: { message: errorDetails } }, generationStartedAt, { width: imageSize.width, height: imageSize.height }, undefined, targetId === nodeId ? run.replacedMedia : targetId === batchRoot?.id ? batchRootMedia : undefined, host.projectId)
                : prev.map((item) => (item.id === targetId || (item.id === batchRoot?.id && item.metadata?.primaryImageId === targetId && item.metadata.taskId === targetTaskIds[targetId]) ? { ...item, metadata: restoreTargetMedia(item.id, { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails, generationFailure: generationFailure(error, rawPrompt || effectivePrompt) }) } : item)));
            return false;
        }
    }));
    const hasSuccess = taskResults.some(Boolean);
    host.setNodes((prev) => prev.map((item) =>
        item.id === nodeId && isConfigNode
            ? { ...item, metadata: { ...item.metadata, status: hasSuccess ? NODE_STATUS_SUCCESS : NODE_STATUS_ERROR } }
            : item.id === rootId && !hasSuccess && (!targetTaskIds[rootId] || (item.metadata?.clientTaskId === targetTaskIds[rootId] && host.isNodeTaskActive(rootId, targetTaskIds[rootId])))
                ? { ...item, metadata: restoreTargetMedia(item.id, { ...item.metadata, status: NODE_STATUS_ERROR }) }
                : item,
    ));
}

