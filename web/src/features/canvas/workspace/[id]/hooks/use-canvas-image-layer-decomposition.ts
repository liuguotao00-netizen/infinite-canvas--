import { useCallback, useEffect, useRef, useState } from "react";
import { nanoid } from "nanoid";

import { generationFromConfig } from "@/shared/lib/asset-generation";
import type { CanvasNodeData } from "@/shared/types/canvas";
import {
    createImageLayerDecompositionService,
    type ImageLayerDecompositionPorts,
    type ImageLayerTaskProgress,
} from "../../../media/application/image-layer-decomposition";
import {
    imageLayerDecompositionAvailability,
    imageLayerDecompositionSourceError,
    type ImageLayerDecompositionPayload,
} from "../../../media/domain/image-layer-plan";
import { imageLayerDecompositionSourceIdentity } from "../../../media/domain/image-layer-result";
import type { CanvasImageLayerTask } from "../../../media/domain/image-layer-task";
import { buildGenerationConfig } from "../../../generation/domain/config";
import type { CanvasSession } from "./use-canvas-editor";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasImageLayerDecompositionDeps = Pick<CanvasPageState,
    | "message"
    | "effectiveConfig"
    | "projectId"
    | "setLayerDecomposeNodeId"
    | "readCurrentProject"
    | "generationRuntime"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setDialogNodeId"
>;

function isAbortError(error: unknown, signal: AbortSignal) {
    return (
        signal.aborted
        || (error instanceof Error && error.name === "AbortError")
        || (typeof DOMException !== "undefined" && error instanceof DOMException && error.name === "AbortError")
    );
}

function clampPercent(value: number) {
    return Number.isFinite(value) ? Math.max(0, Math.min(100, Math.round(value))) : 0;
}

/**
 * 图层拆分控制器（对齐影策极简一键直达）：
 * - 点击「开始拆分」立即关闭弹窗，并在后台全自动连续完成规划与图层拆分；
 * - 统一复用 shared/generation-runtime 托管版本与取消；
 * - 成功一次原子写入画布图层组，失败/取消不写入节点，过期回调按版本丢弃。
 */
export function useCanvasImageLayerDecomposition(page: CanvasPageState, session: CanvasSession) {
    const deps: CanvasImageLayerDecompositionDeps = {
        message: page.message,
        effectiveConfig: page.effectiveConfig,
        projectId: page.projectId,
        setLayerDecomposeNodeId: page.setLayerDecomposeNodeId,
        readCurrentProject: page.readCurrentProject,
        generationRuntime: page.generationRuntime,
        setSelectedNodeIds: page.setSelectedNodeIds,
        setSelectedConnectionId: page.setSelectedConnectionId,
        setDialogNodeId: page.setDialogNodeId,
    };
    const latest = useRef({ deps, session });
    latest.current = { deps, session };
    const [task, setTask] = useState<CanvasImageLayerTask | null>(null);
    const activeRunRef = useRef<{ id: string; runtimeKey: string; version: number; signal: AbortSignal } | null>(null);
    const lastRequestRef = useRef<{ sourceNodeId: string; sourceKey: string; payload: ImageLayerDecompositionPayload } | null>(null);

    const cancelActive = useCallback(() => {
        const active = activeRunRef.current;
        if (!active) return;
        activeRunRef.current = null;
        latest.current.deps.generationRuntime.cancel(active.runtimeKey);
    }, []);

    useEffect(() => {
        const abort = () => cancelActive();
        session.signal.addEventListener("abort", abort);
        return () => {
            session.signal.removeEventListener("abort", abort);
            cancelActive();
        };
    }, [cancelActive, session.signal]);

    const serviceRef = useRef<ReturnType<typeof createImageLayerDecompositionService> | null>(null);
    if (!serviceRef.current) {
        const ports: ImageLayerDecompositionPorts = {
            readCurrentNode: (nodeId) => latest.current.deps.readCurrentProject()?.nodes.find((node) => node.id === nodeId),
            inspectSource: (source, signal) => latest.current.session.inspectImageLayerSource(source, signal),
            plan: (input) => latest.current.session.planImageLayers({ ...input, projectId: latest.current.deps.projectId }),
            submitTask: (input) => {
                const { deps: current, session: activeSession } = latest.current;
                return activeSession.runImageLayerDecompositionTask({
                    ...input,
                    projectId: current.projectId,
                    generation: generationFromConfig(input.config),
                });
            },
            materialize: (input) => latest.current.session.materializeImageLayerOutputs(input),
            materializeLocal: (input) => latest.current.session.materializeImageLayerLocal(input),
            commitDerived: (source, children, edges) => latest.current.session.editor.upsertDerived(source, children, edges),
            newTaskId: () => nanoid(),
        };
        serviceRef.current = createImageLayerDecompositionService(ports);
    }

    const cancelTask = useCallback(() => {
        const active = activeRunRef.current;
        if (!active) return;
        setTask((current) =>
            current && (current.status === "running" || current.status === "cancelling")
                ? { ...current, status: "cancelling", detail: "正在取消..." }
                : current,
        );
        latest.current.deps.generationRuntime.cancel(active.runtimeKey);
    }, []);

    const dismissTask = useCallback(() => {
        if (!activeRunRef.current) setTask(null);
    }, []);

    const runDecomposition = useCallback(async (source: CanvasNodeData, payload: ImageLayerDecompositionPayload) => {
        const { deps: current, session: activeSession } = latest.current;
        if (activeRunRef.current) {
            current.message.info("已有图层拆分任务正在执行，可在左下角查看进度或取消");
            return;
        }
        const runId = nanoid();
        const runtimeKey = `${current.projectId}:image-layer:${runId}`;
        const { entry, controller } = current.generationRuntime.beginRun(runtimeKey, runId);
        const onSessionAbort = () => controller.abort(new DOMException("画布已关闭", "AbortError"));
        activeSession.signal.addEventListener("abort", onSessionAbort, { once: true });
        activeRunRef.current = { id: runId, runtimeKey, version: entry.version, signal: controller.signal };
        lastRequestRef.current = { sourceNodeId: source.id, sourceKey: imageLayerDecompositionSourceIdentity(source.metadata), payload };
        setTask({
            id: runId,
            sourceNodeId: source.id,
            title: source.title || "图片",
            status: "running",
            progress: 5,
            stage: "planning",
            detail: "正在分析图片结构...",
            resultIds: [],
        });

        const report = (progress: ImageLayerTaskProgress) => {
            if (controller.signal.aborted || activeRunRef.current?.id !== runId) return;
            setTask((currentTask) => {
                if (!currentTask || currentTask.id !== runId || currentTask.status !== "running") return currentTask;
                return {
                    ...currentTask,
                    stage: progress.stage ?? currentTask.stage,
                    progress: progress.percent === undefined ? currentTask.progress : Math.max(currentTask.progress, clampPercent(progress.percent)),
                    detail: progress.detail ?? currentTask.detail,
                };
            });
        };

        try {
            const config = { ...buildGenerationConfig(current.effectiveConfig, source, "image"), count: "1" };
            const result = await serviceRef.current!.run(source, payload, config, {
                signal: controller.signal,
                onProgress: report,
                onNodeCreated: (rootId) => {
                    if (!current.generationRuntime.isCurrent(runtimeKey, entry.version)) return;
                    current.setSelectedNodeIds(new Set([rootId]));
                    current.setSelectedConnectionId(null);
                    current.setDialogNodeId(null);
                },
            });
            if (!current.generationRuntime.isCurrent(runtimeKey, entry.version)) return;
            if (activeRunRef.current?.id !== runId) return;
            setTask((currentTask) =>
                currentTask?.id === runId
                    ? {
                          ...currentTask,
                          status: "succeeded",
                          progress: 100,
                          stage: "extract",
                          detail: result.incomplete
                              ? `已完成 ${result.incomplete.completed}/${result.incomplete.total} 个图层`
                              : `已生成 ${result.layerIds.length} 个图层`,
                          resultIds: [result.rootId, ...result.layerIds],
                      }
                    : currentTask,
            );
            current.generationRuntime.settle(runtimeKey, entry.version, { status: "succeeded", taskId: runId });
            current.message.success(result.incomplete ? `已生成 ${result.layerIds.length} 个图层，部分结果未完成` : `已生成 ${result.layerIds.length} 个图层`);
        } catch (error) {
            const runtimeStatus = current.generationRuntime.get(runtimeKey);
            const cancelled = activeRunRef.current?.id !== runId || runtimeStatus?.status === "stopped" || isAbortError(error, controller.signal);
            if (cancelled) {
                if (activeRunRef.current?.id === runId) {
                    setTask((currentTask) => (currentTask?.id === runId ? { ...currentTask, status: "cancelled", detail: "已取消图层拆分" } : currentTask));
                }
                if (runtimeStatus && current.generationRuntime.isCurrent(runtimeKey, entry.version)) {
                    current.generationRuntime.settle(runtimeKey, entry.version, { status: "stopped" });
                }
            } else {
                const detail = error instanceof Error && error.message ? error.message : "图层拆分失败";
                setTask((currentTask) => (currentTask?.id === runId ? { ...currentTask, status: "failed", detail } : currentTask));
                current.message.error(detail);
                if (current.generationRuntime.isCurrent(runtimeKey, entry.version)) {
                    current.generationRuntime.settle(runtimeKey, entry.version, { status: "failed", error: detail });
                }
            }
        } finally {
            activeSession.signal.removeEventListener("abort", onSessionAbort);
            if (activeRunRef.current?.id === runId) activeRunRef.current = null;
        }
    }, []);

    const open = useCallback((node: CanvasNodeData) => {
        const { deps: current } = latest.current;
        if (activeRunRef.current) {
            current.message.info("已有图层拆分任务正在执行，可在左下角查看进度或取消");
            return;
        }
        const sourceError = imageLayerDecompositionSourceError(node);
        if (sourceError) {
            current.message.warning(sourceError);
            return;
        }
        current.setLayerDecomposeNodeId(node.id);
    }, []);

    /** 点击「开始拆分」后立即关闭弹窗并在后台全自动连续执行。 */
    const confirm = useCallback(
        (node: CanvasNodeData, payload: ImageLayerDecompositionPayload) => {
            const { deps: current } = latest.current;
            if (activeRunRef.current) {
                current.message.info("已有图层拆分任务正在执行，可在左下角查看进度或取消");
                return;
            }
            current.setLayerDecomposeNodeId(null);
            void runDecomposition(node, payload);
        },
        [runDecomposition],
    );

    const retryTask = useCallback(() => {
        const { deps: current } = latest.current;
        if (activeRunRef.current) return;
        const last = lastRequestRef.current;
        if (!last) return;
        const live = current.readCurrentProject()?.nodes.find((node) => node.id === last.sourceNodeId);
        if (!live) {
            setTask((currentTask) => (currentTask ? { ...currentTask, status: "failed", detail: "找不到源图片节点，请重新打开图层拆分" } : currentTask));
            return;
        }
        if (imageLayerDecompositionSourceIdentity(live.metadata) !== last.sourceKey) {
            setTask((currentTask) => (currentTask ? { ...currentTask, status: "failed", detail: "原图已变化，请重新打开图层拆分" } : currentTask));
            return;
        }
        const availability = imageLayerDecompositionAvailability(live, current.effectiveConfig);
        if (!availability.available) {
            setTask((currentTask) => (currentTask ? { ...currentTask, status: "failed", detail: availability.reason } : currentTask));
            return;
        }
        void runDecomposition(live, last.payload);
    }, [runDecomposition]);

    const close = useCallback(() => {
        latest.current.deps.setLayerDecomposeNodeId(null);
    }, []);

    return { task, open, close, confirm, cancelTask, retryTask, dismissTask };
}

export type CanvasImageLayerDecompositionModel = ReturnType<typeof useCanvasImageLayerDecomposition>;
