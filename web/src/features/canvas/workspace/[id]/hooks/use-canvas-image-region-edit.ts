import { useCallback, useRef } from "react";
import { nanoid } from "nanoid";

import { canvasImageTaskErrorMessage } from "@/shared/api/image";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { generationTaskFailedStatus } from "@/shared/lib/generation-task-status";
import { deleteStoredImages } from "@/shared/media/image-storage";
import { createCanvasImageTask } from "@/shared/runtime-bridge";
import type { ReferenceImage } from "@/shared/types/image";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { buildGenerationNodeTitle } from "@/features/canvas/lib/canvas-generation-title";
import { metadataFromConfig } from "@/features/canvas/lib/generation-contract";
import { imageExecutionCapabilities } from "@/features/canvas/lib/model-capability-resolution";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { generationFailure } from "../../../generation/domain/batch";
import { buildGenerationConfig } from "../../../generation/domain/config";
import {
    buildRegionEditPrompt,
    resolveRegionEditSubmissionStrategy,
    type CanvasImageRegionEditPayload,
} from "../../../media/domain/image-region-edit";
import {
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    applyGenerationTaskResultToNodes,
    canvasTaskHasMedia,
    getGenerationCount,
    parseCanvasTaskTime,
} from "../../canvas-generation-task-sync";
import {
    buildImageGenerationMetadata,
    NODE_STATUS_ERROR,
    NODE_STATUS_LOADING,
    persistGeneratedImageReferences,
} from "../../canvas-image-generation-shared";
import type { RegionEditCanvasRenderers } from "../../components/canvas-node-region-edit-dialog";
import { imageNodeSizeFromRatio } from "../../utils/canvas-node-size";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import type { CanvasSession } from "./use-canvas-editor";
import { setCanvasNodeTaskProgressWithMirror } from "./use-canvas-generation-store";
import type { CanvasNodeTasksModel } from "./use-canvas-node-tasks";
import type { CanvasPageState } from "./use-canvas-page-state";

type NodeTasksPort = Pick<CanvasNodeTasksModel, "submitNodeTask" | "isNodeTaskActive">;

type CanvasImageRegionEditDeps = Pick<
    CanvasPageState,
    | "message"
    | "effectiveConfig"
    | "isAiConfigReady"
    | "openConfigDialog"
    | "projectId"
    | "setRegionEditNodeId"
    | "nodesRef"
    | "setNodes"
    | "connectionsRef"
    | "setConnections"
    | "readCurrentProject"
    | "generationRuntime"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
>;

function sourceImageReference(source: CanvasNodeData): ReferenceImage {
    const content = source.metadata?.content?.trim() || "";
    return {
        id: source.id,
        name: `image-${source.id}.png`,
        type: source.metadata?.mimeType || "image/png",
        dataUrl: content,
        ...(content && !content.startsWith("data:") ? { url: content } : {}),
        ...(source.metadata?.storageKey ? { storageKey: source.metadata.storageKey } : {}),
    };
}

/**
 * 区域编辑执行编排 Hook：
 * - 统一校验源图与模型能力，按 `resolveRegionEditSubmissionStrategy` 决定是否附带蓝色编号参考图与透明蒙版；
 * - 支持单张与批量（`count > 1` 建立 `isBatchRoot` + 子节点组），经 `session.editor.appendDerived` 原子落位与连线；
 * - 逐项经 `nodeTasks.submitNodeTask` + `createCanvasImageTask` 提交并透传 `projectId` 同步结果与瞬态进度。
 */
export function useCanvasImageRegionEdit(
    page: CanvasImageRegionEditDeps,
    session: CanvasSession,
    nodeTasks: NodeTasksPort,
    injectedRenderers?: RegionEditCanvasRenderers,
) {
    const latest = useRef({ page, session, nodeTasks });
    latest.current = { page, session, nodeTasks };

    const open = useCallback((node: CanvasNodeData) => {
        const { page: current } = latest.current;
        if (!isCanvasImageNodeType(node.type)) {
            current.message.warning("只有图片节点支持区域标注");
            return;
        }
        if (node.metadata?.locked) {
            current.message.warning("节点已锁定，无法进行区域标注");
            return;
        }
        if (!node.metadata?.content && !node.metadata?.previewContent && !node.metadata?.storageKey) {
            current.message.warning("图片尚未就绪，无法进行区域标注");
            return;
        }
        current.setRegionEditNodeId(node.id);
    }, []);

    const close = useCallback(() => {
        latest.current.page.setRegionEditNodeId(null);
    }, []);

    const confirm = useCallback(async (source: CanvasNodeData, payload: CanvasImageRegionEditPayload) => {
        const { page: current, session: activeSession, nodeTasks: tasks } = latest.current;
        const liveSource =
            current.readCurrentProject()?.nodes.find((item) => item.id === source.id)
            ?? current.nodesRef.current.find((item) => item.id === source.id)
            ?? source;
        if (!liveSource.metadata?.content && !liveSource.metadata?.storageKey) {
            current.message.error("原图不可用，无法发起区域编辑");
            return;
        }

        const baseConfig = buildGenerationConfig(current.effectiveConfig, liveSource, "image");
        const overrides = payload.generationConfig || {};
        const model = overrides.imageModel || overrides.model || baseConfig.imageModel || baseConfig.model;
        const imageChannelId = overrides.imageChannelId ?? baseConfig.imageChannelId;
        const mergedConfig = {
            ...baseConfig,
            ...overrides,
            model,
            imageModel: model,
            imageChannelId,
            activeChannelId: imageChannelId || baseConfig.activeChannelId,
        };

        if (!current.isAiConfigReady(mergedConfig, mergedConfig.model)) {
            current.openConfigDialog(true);
            return;
        }

        const capabilities = imageExecutionCapabilities(mergedConfig, mergedConfig.model, mergedConfig.imageChannelId);
        const strategy = resolveRegionEditSubmissionStrategy(capabilities);
        if (!strategy.canSubmit) {
            current.message.error(strategy.reason || "所选模型不支持区域编辑");
            return;
        }

        const compiledPrompt = buildRegionEditPrompt({
            prompt: payload.prompt,
            regions: payload.regions,
            size: payload.size,
            annotatedReference: strategy.useAnnotatedReference,
            mask: strategy.useMask,
        });

        const sourceRef = sourceImageReference(liveSource);
        const annotatedRef: ReferenceImage = {
            id: `${liveSource.id}-region-annotated`,
            name: "region-annotated.jpg",
            type: "image/jpeg",
            dataUrl: payload.annotatedDataUrl,
        };
        const rawReferenceImages: ReferenceImage[] = strategy.useAnnotatedReference ? [sourceRef, annotatedRef] : [sourceRef];
        const rawMask: ReferenceImage | undefined =
            strategy.useMask && payload.maskDataUrl
                ? {
                      id: `${liveSource.id}-region-mask`,
                      name: "mask.png",
                      type: "image/png",
                      role: "mask",
                      dataUrl: payload.maskDataUrl,
                  }
                : undefined;

        let referenceImages: ReferenceImage[];
        let mask: ReferenceImage | undefined;
        let uploadedKeys: string[] = [];
        try {
            const persisted = await persistGeneratedImageReferences(rawReferenceImages, rawMask, activeSession.signal);
            referenceImages = persisted.references;
            mask = persisted.mask;
            uploadedKeys = persisted.uploadedKeys;
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                current.message.error(error instanceof Error && error.message ? error.message : "上传区域标注资源失败");
            }
            return;
        }

        const count = Math.min(strategy.maxOutputs, getGenerationCount(mergedConfig.count));
        const createBatchRoot = count > 1;
        const startedAt = Date.now();
        const title = buildGenerationNodeTitle(payload.prompt, "区域编辑结果");
        const imageSize = imageNodeSizeFromRatio(mergedConfig.size) || { width: liveSource.width, height: liveSource.height };
        const generationMetadata = buildImageGenerationMetadata("edit", mergedConfig, count, referenceImages, mask);
        const contractMetadata = metadataFromConfig("image", compiledPrompt, { ...mergedConfig, count: String(count) });

        const rootId = nanoid();
        const childIds = createBatchRoot ? Array.from({ length: count }, () => nanoid()) : [];
        const targetIds = createBatchRoot ? childIds : [rootId];
        const targetTaskIds = Object.fromEntries(targetIds.map((id) => [id, `client_image_task_${nanoid()}`]));
        const primaryTargetId = targetIds[0];

        const rootNode: CanvasNodeData = {
            id: rootId,
            type: CanvasNodeType.Image,
            title,
            position: { x: liveSource.position.x + liveSource.width + 96, y: liveSource.position.y },
            width: imageSize.width,
            height: imageSize.height,
            metadata: {
                ...contractMetadata,
                ...generationMetadata,
                prompt: compiledPrompt,
                composerContent: payload.prompt,
                generationMode: "image",
                status: NODE_STATUS_LOADING,
                startedAt,
                clientTaskId: createBatchRoot ? undefined : targetTaskIds[rootId],
                taskId: targetTaskIds[primaryTargetId],
                primaryImageId: createBatchRoot ? primaryTargetId : undefined,
                isBatchRoot: createBatchRoot || undefined,
                batchChildIds: createBatchRoot ? childIds : undefined,
                imageBatchExpanded: createBatchRoot ? true : undefined,
                batchUsesReferenceImages: true,
                errorDetails: undefined,
                generationFailure: undefined,
            },
        };

        const childNodes: CanvasNodeData[] = childIds.map((id, index) => ({
            id,
            type: CanvasNodeType.Image,
            title,
            position: {
                x: rootNode.position.x + rootNode.width + 120 + (index % 2) * (imageSize.width + 36),
                y: rootNode.position.y + Math.floor(index / 2) * (imageSize.height + 36),
            },
            width: imageSize.width,
            height: imageSize.height,
            metadata: {
                ...contractMetadata,
                ...generationMetadata,
                prompt: compiledPrompt,
                composerContent: payload.prompt,
                generationMode: "image",
                status: NODE_STATUS_LOADING,
                startedAt,
                clientTaskId: targetTaskIds[id],
                taskId: targetTaskIds[id],
                batchRootId: rootId,
                errorDetails: undefined,
                generationFailure: undefined,
            },
        }));

        const derivedChildren = createBatchRoot ? [rootNode, ...childNodes] : [rootNode];
        const derivedEdges = createBatchRoot
            ? [{ fromId: liveSource.id, toId: rootId }, ...childIds.map((childId) => ({ fromId: rootId, toId: childId }))]
            : undefined;

        if (!activeSession.editor.appendDerived(liveSource, derivedChildren, derivedEdges)) {
            if (uploadedKeys.length) await deleteStoredImages(uploadedKeys).catch(() => undefined);
            current.message.error("原图已变更，未发起区域编辑");
            return;
        }

        current.setRegionEditNodeId(null);
        current.setSelectedNodeIds(new Set([rootId]));
        current.setSelectedConnectionId(null);

        const taskSetNodes: typeof current.setNodes = (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => current.setNodes(update));
        const taskSetConnections: typeof current.setConnections = (update) =>
            runWithCanvasChangeOrigin({ kind: "task" }, () => current.setConnections(update));

        const results = await Promise.all(
            targetIds.map(async (targetId) => {
                const clientTaskId = targetTaskIds[targetId];
                const mirrorRootId = createBatchRoot && targetId === primaryTargetId ? rootId : undefined;
                try {
                    const generation = generationFromConfig(mergedConfig, Date.now() - startedAt);
                    const task = await tasks.submitNodeTask(targetId, clientTaskId, (taskSignal, onServerTask) =>
                        createCanvasImageTask({ ...mergedConfig, count: "1" }, compiledPrompt, referenceImages, {
                            signal: taskSignal,
                            onServerTask,
                            nodeId: targetId,
                            sourceId: current.projectId,
                            clientTaskId,
                            ...(mask ? { mask } : {}),
                            generation,
                        }),
                    );
                    if (!tasks.isNodeTaskActive(targetId, clientTaskId)) return true;

                    if (typeof task.progress === "number" && !canvasTaskHasMedia(task, "image")) {
                        setCanvasNodeTaskProgressWithMirror(current.projectId, targetId, task.progress, mirrorRootId);
                    }

                    if (!canvasTaskHasMedia(task, "image") && mirrorRootId && task.id) {
                        taskSetNodes((prev) =>
                            prev.map((item) =>
                                item.id === mirrorRootId && item.metadata?.primaryImageId === targetId
                                    ? {
                                          ...item,
                                          metadata: {
                                              ...item.metadata,
                                              taskId: task.id,
                                              startedAt: parseCanvasTaskTime(task.startedAt ?? task.createdAt) || startedAt,
                                          },
                                      }
                                    : item,
                            ),
                        );
                    }

                    await applyGenerationTaskResultToNodes({
                        runtime: current.generationRuntime,
                        nodeId: targetId,
                        canvasId: current.projectId,
                        task,
                        kind: "image",
                        generation,
                        signal: activeSession.signal,
                        nodesRef: current.nodesRef,
                        setNodes: taskSetNodes,
                        connectionsRef: current.connectionsRef,
                        setConnections: taskSetConnections,
                        commitNodes: (nodes, ready) => {
                            if (!tasks.isNodeTaskActive(targetId, clientTaskId)) return nodes;
                            let next = applyCanvasImageTaskUpdate(
                                nodes,
                                targetId,
                                ready,
                                startedAt,
                                imageSize,
                                clientTaskId,
                                undefined,
                                current.projectId,
                            );
                            if (mirrorRootId) {
                                // 先对齐镜像主卡的 taskId，使 applyCanvasImageTaskUpdate 顺利同步首张结果与尺寸。
                                next = next.map((item) =>
                                    item.id === mirrorRootId && item.metadata?.primaryImageId === targetId
                                        ? { ...item, metadata: { ...item.metadata, taskId: ready.id } }
                                        : item,
                                );
                                next = applyCanvasImageTaskUpdate(
                                    next,
                                    mirrorRootId,
                                    ready,
                                    startedAt,
                                    imageSize,
                                    undefined,
                                    undefined,
                                    current.projectId,
                                );
                            }
                            return next;
                        },
                        commitConnections: (connections, ready) =>
                            tasks.isNodeTaskActive(targetId, clientTaskId)
                                ? applyCanvasImageTaskConnections(connections, targetId, ready, createBatchRoot ? rootId : undefined)
                                : connections,
                    });

                    if (generationTaskFailedStatus(task.status)) {
                        if (!createBatchRoot) current.message.error(canvasImageTaskErrorMessage(task) || "区域编辑失败");
                        return false;
                    }
                    return true;
                } catch (error) {
                    if (!tasks.isNodeTaskActive(targetId, clientTaskId)) return true;
                    const errorDetails = error instanceof Error && error.message ? error.message : "区域编辑失败";
                    setCanvasNodeTaskProgressWithMirror(current.projectId, targetId, null, mirrorRootId);
                    taskSetNodes((prev) =>
                        prev.map((item) =>
                            item.id === targetId && item.metadata?.clientTaskId === clientTaskId
                                ? {
                                      ...item,
                                      metadata: {
                                          ...item.metadata,
                                          status: NODE_STATUS_ERROR,
                                          errorDetails,
                                          generationFailure: generationFailure(error, payload.prompt),
                                      },
                                  }
                                : item,
                        ),
                    );
                    if (!createBatchRoot) current.message.error(errorDetails);
                    return false;
                }
            }),
        );

        if (createBatchRoot && !results.some(Boolean)) {
            current.message.error("区域编辑失败");
            taskSetNodes((prev) =>
                prev.map((item) =>
                    item.id === rootId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR } } : item,
                ),
            );
        }
    }, []);

    return {
        open,
        close,
        confirm,
        renderers: injectedRenderers ?? session.regionEditRenderers,
    };
}

export type CanvasImageRegionEditModel = ReturnType<typeof useCanvasImageRegionEdit>;
