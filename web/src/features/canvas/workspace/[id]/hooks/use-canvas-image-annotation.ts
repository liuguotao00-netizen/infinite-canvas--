import { useCallback, useRef } from "react";
import { nanoid } from "nanoid";

import { canvasImageTaskErrorMessage } from "@/shared/api/image";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { generationTaskFailedStatus } from "@/shared/lib/generation-task-status";
import { deleteStoredImages, uploadImage } from "@/shared/media/image-storage";
import { createCanvasImageTask } from "@/shared/runtime-bridge";
import type { ReferenceImage } from "@/shared/types/image";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { metadataFromConfig } from "@/features/canvas/lib/generation-contract";
import { imageExecutionCapabilities } from "@/features/canvas/lib/model-capability-resolution";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { generationFailure } from "../../../generation/domain/batch";
import { buildGenerationConfig } from "../../../generation/domain/config";
import {
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    applyGenerationTaskResultToNodes,
    canvasTaskHasMedia,
} from "../../canvas-generation-task-sync";
import {
    buildImageGenerationMetadata,
    NODE_STATUS_ERROR,
    NODE_STATUS_LOADING,
    persistGeneratedImageReferences,
} from "../../canvas-image-generation-shared";
import type { CanvasImageAnnotationEditPayload } from "../../components/canvas-node-annotation-dialog";
import { imageMetadata } from "../../utils/canvas-node-helpers";
import { fitNodeSize } from "../../utils/canvas-node-size";
import { canvasNodePrompt } from "../../utils/canvas-resource-references";
import type { CanvasSession } from "./use-canvas-editor";
import { setCanvasNodeTaskProgressWithMirror } from "./use-canvas-generation-store";
import type { CanvasNodeTasksModel } from "./use-canvas-node-tasks";
import type { CanvasPageState } from "./use-canvas-page-state";

type NodeTasksPort = Pick<CanvasNodeTasksModel, "submitNodeTask" | "isNodeTaskActive">;

type CanvasImageAnnotationDeps = Pick<
    CanvasPageState,
    | "message"
    | "effectiveConfig"
    | "isAiConfigReady"
    | "openConfigDialog"
    | "projectId"
    | "nodesRef"
    | "setNodes"
    | "connectionsRef"
    | "setConnections"
    | "readCurrentProject"
    | "generationRuntime"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setAnnotationDialog"
>;

function sanitizeFilenameBase(title: string | undefined) {
    return (title || "annotated").replace(/[\\/:*?"<>|]+/g, "_").trim() || "annotated";
}

/**
 * 多色自由涂鸦标注 & 按标注改图执行 Hook：
 * - `saveAnnotatedNode`：合成 PNG 上传并在右侧创建新 Image 节点与连线（带会话中止清理保护）；
 * - `submitAnnotationEdit`：按模型参考图上限自动分流（>=2 图发原图+纯透明标注层双图；1 图降级发原图叠加彩色涂鸦合成单图；均不传 `mask`）。
 */
export function useCanvasImageAnnotation(
    page: CanvasImageAnnotationDeps,
    session: CanvasSession,
    nodeTasks: NodeTasksPort,
) {
    const latest = useRef({ page, session, nodeTasks });
    latest.current = { page, session, nodeTasks };

    const saveAnnotatedNode = useCallback(async (source: CanvasNodeData, blob: Blob, width: number, height: number) => {
        const { page: current, session: activeSession } = latest.current;
        if (activeSession.signal.aborted) return null;
        const hideLoading = current.message.loading("正在保存标注图片...", 0);
        let uploadedKey = "";
        try {
            const file = new File([blob], `${sanitizeFilenameBase(source.title)}-annotated.png`, { type: "image/png" });
            const uploaded = await uploadImage(file);
            uploadedKey = uploaded.storageKey;
            if (activeSession.signal.aborted) {
                if (uploadedKey) await deleteStoredImages([uploadedKey]).catch(() => undefined);
                return null;
            }
            const naturalWidth = uploaded.width || width || source.metadata?.naturalWidth || source.width;
            const naturalHeight = uploaded.height || height || source.metadata?.naturalHeight || source.height;
            const fitted = fitNodeSize(naturalWidth, naturalHeight);
            const childId = nanoid();
            const child: CanvasNodeData = {
                id: childId,
                type: CanvasNodeType.Image,
                title: `${source.title || "图片"} · 标注`,
                position: { x: source.position.x + source.width + 96, y: source.position.y },
                width: fitted.width,
                height: fitted.height,
                metadata: {
                    ...imageMetadata({ ...uploaded, width: naturalWidth, height: naturalHeight }),
                    composerContent: canvasNodePrompt(source),
                },
            };
            if (!activeSession.editor.appendDerived(source, [child])) {
                if (uploadedKey) await deleteStoredImages([uploadedKey]).catch(() => undefined);
                current.message.error("原图已变更，未保存标注图片");
                return null;
            }
            uploadedKey = "";
            current.setAnnotationDialog?.(null);
            current.setSelectedNodeIds(new Set([childId]));
            current.setSelectedConnectionId(null);
            current.message.success("已保存为新图片节点");
            return childId;
        } catch (error) {
            if (uploadedKey) await deleteStoredImages([uploadedKey]).catch(() => undefined);
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                current.message.error(error instanceof Error && error.message ? error.message : "保存标注图片失败");
            }
            return null;
        } finally {
            hideLoading();
        }
    }, []);

    const submitAnnotationEdit = useCallback(async (source: CanvasNodeData, payload: CanvasImageAnnotationEditPayload) => {
        const { page: current, session: activeSession, nodeTasks: tasks } = latest.current;
        const liveSource =
            current.readCurrentProject()?.nodes.find((item) => item.id === source.id)
            ?? current.nodesRef.current.find((item) => item.id === source.id)
            ?? source;
        if (!liveSource.metadata?.content && !liveSource.metadata?.storageKey && !payload.sourceDataUrl) {
            current.message.error("原图不可用，无法提交标注编辑");
            return;
        }

        const baseConfig = buildGenerationConfig(current.effectiveConfig, liveSource, "image");
        const model = payload.model || baseConfig.imageModel || baseConfig.model;
        const imageChannelId = payload.channelId ?? baseConfig.imageChannelId;
        const mergedConfig = {
            ...baseConfig,
            ...(payload.configPatch || {}),
            model,
            imageModel: model,
            imageChannelId,
            activeChannelId: imageChannelId || baseConfig.activeChannelId,
            count: "1",
        };

        if (!current.isAiConfigReady(mergedConfig, mergedConfig.model)) {
            current.openConfigDialog(true);
            return;
        }

        const capabilities = imageExecutionCapabilities(mergedConfig, mergedConfig.model, mergedConfig.imageChannelId);
        if (!capabilities.available || capabilities.maxReferenceImages < 1) {
            current.message.error("当前模型不支持参考图编辑，请切换支持图生图/编辑的模型");
            return;
        }

        const singleImageMode = capabilities.maxReferenceImages === 1;
        let rawReferenceImages: ReferenceImage[];
        if (singleImageMode) {
            if (!payload.compositeDataUrl?.trim()) {
                current.message.error("标注合成图不可用，无法提交标注编辑");
                return;
            }
            rawReferenceImages = [
                {
                    id: `${liveSource.id}-annotated`,
                    name: "annotated-source.png",
                    type: "image/png",
                    dataUrl: payload.compositeDataUrl,
                },
            ];
        } else {
            const sourceContent = liveSource.metadata?.content?.trim() || "";
            const sourceRef: ReferenceImage = {
                id: liveSource.id,
                name: `image-${liveSource.id}.png`,
                type: liveSource.metadata?.mimeType || "image/png",
                dataUrl: payload.sourceDataUrl || sourceContent,
                ...(sourceContent && !sourceContent.startsWith("data:") ? { url: sourceContent } : {}),
                ...(liveSource.metadata?.storageKey ? { storageKey: liveSource.metadata.storageKey } : {}),
            };
            const annotationRef: ReferenceImage = {
                id: `${liveSource.id}-annotation`,
                name: "annotation.png",
                type: "image/png",
                dataUrl: payload.annotatedDataUrl,
            };
            rawReferenceImages = [sourceRef, annotationRef];
        }

        let referenceImages: ReferenceImage[];
        let uploadedKeys: string[] = [];
        try {
            const persisted = await persistGeneratedImageReferences(rawReferenceImages, undefined, activeSession.signal);
            referenceImages = persisted.references;
            uploadedKeys = persisted.uploadedKeys;
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                current.message.error(error instanceof Error && error.message ? error.message : "上传标注图片失败");
            }
            return;
        }

        const childId = nanoid();
        const clientTaskId = `client_image_task_${nanoid()}`;
        const startedAt = Date.now();
        const prompt = payload.prompt.trim();
        if (!prompt) {
            if (uploadedKeys.length) await deleteStoredImages(uploadedKeys).catch(() => undefined);
            current.message.error("标注编辑提示词不能为空");
            return;
        }
        const childNode: CanvasNodeData = {
            id: childId,
            type: CanvasNodeType.Image,
            title: `${liveSource.title || "图片"} · 标注编辑`,
            position: { x: liveSource.position.x + liveSource.width + 96, y: liveSource.position.y },
            width: liveSource.width,
            height: liveSource.height,
            metadata: {
                ...metadataFromConfig("image", prompt, mergedConfig),
                ...buildImageGenerationMetadata("edit", mergedConfig, 1, referenceImages),
                prompt,
                generationMode: "image",
                status: NODE_STATUS_LOADING,
                startedAt,
                clientTaskId,
                taskId: clientTaskId,
                errorDetails: undefined,
                generationFailure: undefined,
            },
        };

        if (!activeSession.editor.appendDerived(liveSource, [childNode])) {
            if (uploadedKeys.length) await deleteStoredImages(uploadedKeys).catch(() => undefined);
            current.message.error("原图已变更，未发起标注编辑");
            return;
        }

        current.setAnnotationDialog?.(null);
        current.setSelectedNodeIds(new Set([childId]));
        current.setSelectedConnectionId(null);

        const taskSetNodes: typeof current.setNodes = (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => current.setNodes(update));
        const taskSetConnections: typeof current.setConnections = (update) =>
            runWithCanvasChangeOrigin({ kind: "task" }, () => current.setConnections(update));

        try {
            const generation = generationFromConfig(mergedConfig, Date.now() - startedAt);
            const task = await tasks.submitNodeTask(childId, clientTaskId, (taskSignal, onServerTask) =>
                createCanvasImageTask({ ...mergedConfig, count: "1" }, prompt, referenceImages, {
                    signal: taskSignal,
                    onServerTask,
                    nodeId: childId,
                    sourceId: current.projectId,
                    clientTaskId,
                    generation,
                }),
            );
            if (!tasks.isNodeTaskActive(childId, clientTaskId)) return;

            if (typeof task.progress === "number" && !canvasTaskHasMedia(task, "image")) {
                setCanvasNodeTaskProgressWithMirror(current.projectId, childId, task.progress);
            }

            await applyGenerationTaskResultToNodes({
                runtime: current.generationRuntime,
                nodeId: childId,
                canvasId: current.projectId,
                task,
                kind: "image",
                generation,
                signal: activeSession.signal,
                nodesRef: current.nodesRef,
                setNodes: taskSetNodes,
                connectionsRef: current.connectionsRef,
                setConnections: taskSetConnections,
                commitNodes: (nodes, ready) =>
                    tasks.isNodeTaskActive(childId, clientTaskId)
                        ? applyCanvasImageTaskUpdate(
                              nodes,
                              childId,
                              ready,
                              startedAt,
                              { width: liveSource.width, height: liveSource.height },
                              clientTaskId,
                              undefined,
                              current.projectId,
                          )
                        : nodes,
                commitConnections: (connections, ready) =>
                    tasks.isNodeTaskActive(childId, clientTaskId) ? applyCanvasImageTaskConnections(connections, childId, ready) : connections,
            });

            if (generationTaskFailedStatus(task.status)) {
                current.message.error(canvasImageTaskErrorMessage(task) || "标注编辑失败");
            }
        } catch (error) {
            if (!tasks.isNodeTaskActive(childId, clientTaskId)) return;
            const errorDetails = error instanceof Error && error.message ? error.message : "标注编辑失败";
            setCanvasNodeTaskProgressWithMirror(current.projectId, childId, null);
            taskSetNodes((prev) =>
                prev.map((item) =>
                    item.id === childId && item.metadata?.clientTaskId === clientTaskId
                        ? {
                              ...item,
                              metadata: {
                                  ...item.metadata,
                                  status: NODE_STATUS_ERROR,
                                  errorDetails,
                                  generationFailure: generationFailure(error, prompt),
                              },
                          }
                        : item,
                ),
            );
            current.message.error(errorDetails);
        }
    }, []);

    return { saveAnnotatedNode, submitAnnotationEdit };
}

export type CanvasImageAnnotationModel = ReturnType<typeof useCanvasImageAnnotation>;
