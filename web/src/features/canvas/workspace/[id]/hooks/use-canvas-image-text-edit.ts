import { useCallback, useEffect, useRef } from "react";
import { nanoid } from "nanoid";

import { canvasImageTaskErrorMessage } from "@/shared/api/image";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { createImageTextEditService, type ImageTextEditPorts } from "../../../media/application/image-text-edit";
import {
    imageTextEditAvailability,
    imageTextEditCapability,
    imageTextEditSourceError,
    type CanvasImageTextEditPayload,
    type CanvasImageTextLine,
} from "../../../media/domain/image-text-edit";
import { metadataFromConfig } from "../../../lib/generation-contract";
import { buildGenerationConfig } from "../../../generation/domain/config";
import { generationFailure } from "../../../generation/domain/batch";
import { applyCanvasImageTaskUpdate, applyGenerationTaskResultToNodes } from "../../canvas-generation-task-sync";
import { buildImageGenerationMetadata } from "../../canvas-image-generation-shared";
import type { CanvasSession } from "./use-canvas-editor";
import type { CanvasNodeTasksModel } from "./use-canvas-node-tasks";
import type { CanvasPageState } from "./use-canvas-page-state";

type NodeTasksPort = Pick<CanvasNodeTasksModel, "submitNodeTask" | "isNodeTaskActive">;

type CanvasImageTextEditDeps = Pick<CanvasPageState,
    | "message"
    | "effectiveConfig"
    | "projectId"
    | "setTextEditNodeId"
    | "nodesRef"
    | "setNodes"
    | "connectionsRef"
    | "setConnections"
    | "readCurrentProject"
    | "generationRuntime"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
>;

/** 图内文字编辑：识图/提交编排由应用服务负责，hook 只管理对话框、检测取消与图片任务落盘。 */
export function useCanvasImageTextEdit(page: CanvasPageState, session: CanvasSession, nodeTasks: NodeTasksPort) {
    const deps: CanvasImageTextEditDeps = {
        message: page.message,
        effectiveConfig: page.effectiveConfig,
        projectId: page.projectId,
        setTextEditNodeId: page.setTextEditNodeId,
        nodesRef: page.nodesRef,
        setNodes: page.setNodes,
        connectionsRef: page.connectionsRef,
        setConnections: page.setConnections,
        readCurrentProject: page.readCurrentProject,
        generationRuntime: page.generationRuntime,
        setSelectedNodeIds: page.setSelectedNodeIds,
        setSelectedConnectionId: page.setSelectedConnectionId,
    };
    const latest = useRef({ deps, session, nodeTasks });
    latest.current = { deps, session, nodeTasks };
    const detectionRef = useRef<AbortController | null>(null);

    const abortDetection = useCallback(() => {
        detectionRef.current?.abort(new DOMException("文字识别已取消", "AbortError"));
        detectionRef.current = null;
    }, []);

    useEffect(() => {
        const abort = () => abortDetection();
        session.signal.addEventListener("abort", abort);
        return () => {
            session.signal.removeEventListener("abort", abort);
            abortDetection();
        };
    }, [abortDetection, session.signal]);

    const serviceRef = useRef<ReturnType<typeof createImageTextEditService> | null>(null);
    if (!serviceRef.current) {
        const ports: ImageTextEditPorts = {
            capability: () => {
                const { deps: current } = latest.current;
                const result = imageTextEditCapability(current.effectiveConfig);
                return { available: result.available, reason: result.reason };
            },
            detectText: (node, signal) => {
                const { deps: current, session: activeSession } = latest.current;
                return activeSession.detectImageText({ config: current.effectiveConfig, node, projectId: current.projectId, signal });
            },
            readCurrentNode: (nodeId) => {
                const { deps: current } = latest.current;
                return current.readCurrentProject()?.nodes.find((node) => node.id === nodeId) ?? current.nodesRef.current.find((node) => node.id === nodeId);
            },
            newTaskId: () => `client_image_task_${nanoid()}`,
            createResultNode: ({ source, prompt, clientTaskId, startedAt }) => {
                const { deps: current } = latest.current;
                const config = { ...buildGenerationConfig(current.effectiveConfig, source, "image"), count: "1" };
                const reference = textEditReference(source);
                return {
                    id: nanoid(),
                    type: CanvasNodeType.Image,
                    title: "文字编辑结果",
                    position: { x: source.position.x + source.width + 96, y: source.position.y },
                    width: source.width,
                    height: source.height,
                    metadata: {
                        ...metadataFromConfig("image", prompt, config),
                        ...buildImageGenerationMetadata("edit", config, 1, [reference]),
                        generationMode: "image",
                        status: "loading",
                        startedAt,
                        progress: 0,
                        clientTaskId,
                        taskId: clientTaskId,
                        errorDetails: undefined,
                        generationFailure: undefined,
                    },
                };
            },
            commitDerived: (source, children) => latest.current.session.editor.appendDerived(source, children),
            submitEdit: async ({ node, source, prompt, clientTaskId, startedAt, signal }) => {
                const { deps: current, session: activeSession, nodeTasks: tasks } = latest.current;
                const config = { ...buildGenerationConfig(current.effectiveConfig, node, "image"), count: "1" };
                const reference = textEditReference(source);
                const generation = generationFromConfig(config, Date.now() - startedAt);
                const task = await tasks.submitNodeTask(node.id, clientTaskId, (taskSignal, onServerTask) =>
                    activeSession.submitImageTextEdit({
                        config,
                        prompt,
                        reference,
                        projectId: current.projectId,
                        nodeId: node.id,
                        clientTaskId,
                        signal: taskSignal,
                        onServerTask,
                        generation,
                    }),
                );
                if (!tasks.isNodeTaskActive(node.id, clientTaskId)) return { status: "stopped" as const };
                await applyGenerationTaskResultToNodes({
                    runtime: current.generationRuntime,
                    nodeId: node.id,
                    canvasId: current.projectId,
                    task,
                    kind: "image",
                    generation,
                    signal,
                    nodesRef: current.nodesRef,
                    setNodes: (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => current.setNodes(update)),
                    connectionsRef: current.connectionsRef,
                    setConnections: (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => current.setConnections(update)),
                    commitNodes: (nodes, ready) =>
                        tasks.isNodeTaskActive(node.id, clientTaskId)
                            ? applyCanvasImageTaskUpdate(nodes, node.id, ready, startedAt, { width: source.width, height: source.height }, clientTaskId)
                            : nodes,
                });
                if (generationTaskFailedStatus(task.status)) {
                    return { status: "error" as const, detail: canvasImageTaskErrorMessage(task) || "文字编辑失败" };
                }
                if (generationTaskStoppedStatus(task.status)) return { status: "stopped" as const };
                if (generationTaskCompletedStatus(task.status)) return { status: "success" as const };
                return { status: "loading" as const };
            },
            fail: (nodeId, clientTaskId, error) => {
                const { deps: current } = latest.current;
                const details = error instanceof Error ? error.message : "文字编辑失败";
                runWithCanvasChangeOrigin({ kind: "task" }, () =>
                    current.setNodes((prev) =>
                        prev.map((item) =>
                            item.id === nodeId && item.metadata?.clientTaskId === clientTaskId
                                ? {
                                      ...item,
                                      metadata: {
                                          ...item.metadata,
                                          status: "error",
                                          errorDetails: details,
                                          generationFailure: generationFailure(error, item.metadata?.prompt || ""),
                                      },
                                  }
                                : item,
                        ),
                    ),
                );
            },
            cancelled: (nodeId, clientTaskId) => {
                const { deps: current } = latest.current;
                runWithCanvasChangeOrigin({ kind: "task" }, () =>
                    current.setNodes((prev) =>
                        prev.map((item) =>
                            item.id === nodeId && item.metadata?.clientTaskId === clientTaskId
                                ? {
                                      ...item,
                                      metadata: {
                                          ...item.metadata,
                                          status: "stopped",
                                          errorDetails: undefined,
                                          durationMs: Date.now() - (item.metadata?.startedAt || Date.now()),
                                      },
                                  }
                                : item,
                        ),
                    ),
                );
            },
        };
        serviceRef.current = createImageTextEditService(ports);
    }

    const close = useCallback(() => {
        abortDetection();
        latest.current.deps.setTextEditNodeId(null);
    }, [abortDetection]);

    const open = useCallback(
        (node: CanvasNodeData) => {
            const { deps: current } = latest.current;
            const sourceError = imageTextEditSourceError(node);
            if (sourceError) {
                current.message.warning(sourceError);
                return;
            }
            abortDetection();
            current.setTextEditNodeId(node.id);
        },
        [abortDetection],
    );

    const detect = useCallback(
        async (node: CanvasNodeData): Promise<CanvasImageTextLine[]> => {
            abortDetection();
            const controller = new AbortController();
            detectionRef.current = controller;
            const { deps: current, session: activeSession } = latest.current;
            const onSessionAbort = () => controller.abort(new DOMException("画布已关闭", "AbortError"));
            activeSession.signal.addEventListener("abort", onSessionAbort, { once: true });
            try {
                const live = current.readCurrentProject()?.nodes.find((item) => item.id === node.id) ?? node;
                const availability = imageTextEditAvailability(live, current.effectiveConfig);
                if (!availability.available) throw new Error(availability.reason || "当前图片不可编辑文字");
                return await serviceRef.current!.detect(node.id, controller.signal);
            } finally {
                activeSession.signal.removeEventListener("abort", onSessionAbort);
                if (detectionRef.current === controller) detectionRef.current = null;
            }
        },
        [abortDetection],
    );

    const confirm = useCallback(async (node: CanvasNodeData, payload: CanvasImageTextEditPayload) => {
        const { deps: current, session: activeSession } = latest.current;
        try {
            await serviceRef.current!.run(node, payload, {
                signal: activeSession.signal,
                onNodeCreated: (nodeId) => {
                    current.setTextEditNodeId(null);
                    current.setSelectedNodeIds(new Set([nodeId]));
                    current.setSelectedConnectionId(null);
                },
            });
        } catch (error) {
            if (error instanceof Error && error.name === "AbortError") return;
            const detail = error instanceof Error ? error.message : "文字编辑失败";
            current.message.error(detail);
        }
    }, []);

    return { open, close, detect, confirm };
}

export type CanvasImageTextEditModel = ReturnType<typeof useCanvasImageTextEdit>;

function textEditReference(source: CanvasNodeData) {
    const dataUrl = source.metadata?.content?.trim() || "";
    return {
        id: source.id,
        name: `image-${source.id}.png`,
        type: source.metadata?.mimeType || "image/png",
        dataUrl,
        ...(dataUrl && !dataUrl.startsWith("data:") ? { url: dataUrl } : {}),
        ...(source.metadata?.storageKey ? { storageKey: source.metadata.storageKey } : {}),
    };
}
