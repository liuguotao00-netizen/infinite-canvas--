import { useCallback, useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { stopCanvasTask } from "@/shared/api/canvas-tasks";
import { canvasActiveTasksQueryKey } from "../use-canvas-active-tasks";
import { useCanvasGenerationExecutor } from "../../use-canvas-generation-executor";
import type { CompositeEmotionPort } from "../../canvas-image-emotion";
import type { ColorGradeBakePort } from "../../../generation/domain/node-input-expansion";
import { canvasStoredTaskCompleted, canvasTaskMediaURL, restoreVideoDraftAfterUpgradeFailure } from "../../canvas-generation-task-sync";
import { setCanvasNodeTaskProgress } from "./use-canvas-generation-store";
import { generationTaskFailedStatus } from "@/shared/lib/generation-task-status";
import { restoreMediaFromCurrentVersion, restoreReplacedMedia } from "@/features/canvas/lib/canvas-media-versions";
import type { CanvasAudioTask } from "@/shared/api/audio";
import type { CanvasImageTask } from "@/shared/api/image";
import type { VideoResponse } from "@/shared/api/video";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasNodeTaskRun } from "../../canvas-generation-task-types";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { NODE_STATUS_LOADING } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasNodeTasksDeps = Pick<CanvasPageState,
    | "message"
    | "historyCommitTimerRef"
    | "nodesRef"
    | "nodes"
    | "setNodes"
    | "setConnections"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setRunningNodeId"
    | "setDialogNodeId"
    | "setAngleNodeId"
    | "setLightingNodeId"
    | "connectionsRef"
    | "generationRuntime"
    | "runningRequestRef"
    | "nodeTaskRunsRef"
    | "projectId"
> & Partial<Pick<CanvasPageState, "setEmotionNodeId">>;

/** 节点生成任务编排：提交/记住任务、判定活动、停止任务并挂载生成执行器。 */
export function useCanvasNodeTasks(
    page: CanvasNodeTasksDeps,
    options?: {
        compositeEmotion?: CompositeEmotionPort;
        bakeColorGrade?: ColorGradeBakePort;
    },
) {
    const { message, historyCommitTimerRef, nodesRef, setNodes, setConnections, setSelectedNodeIds, setSelectedConnectionId, setRunningNodeId, setDialogNodeId, setAngleNodeId, setLightingNodeId, setEmotionNodeId, connectionsRef, generationRuntime, runningRequestRef, nodeTaskRunsRef, projectId } = page;
    const taskSetNodes = useCallback<typeof setNodes>((update) => runWithCanvasChangeOrigin({ kind: "task" }, () => setNodes(update)), [setNodes]);
    const taskSetConnections = useCallback<typeof setConnections>((update) => runWithCanvasChangeOrigin({ kind: "task" }, () => setConnections(update)), [setConnections]);
    const runtimeKey = useCallback((nodeId: string) => `${projectId}:${nodeId}`, [projectId]);
    const queryClient = useQueryClient();

    const rememberNodeTask = useCallback(<T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string | undefined, task: T) => {
        const run = nodeTaskRunsRef.current.get(`${nodeId}:${id}`);
        if (!run || run.controller.signal.aborted) return task;
        // 过期运行版本的迟到任务不覆盖当前运行。
        if (run.runtimeManaged && run.runtimeVersion !== undefined && !generationRuntime.isCurrent(runtimeKey(nodeId), run.runtimeVersion)) return task;
        if (run.task && canvasStoredTaskCompleted(run.task) && !canvasStoredTaskCompleted(task) && !generationTaskFailedStatus(task.status)) return task;
        const next = run.mediaSize && run.mediaSize.content === canvasTaskMediaURL(task) ? { ...task, mediaSize: run.mediaSize } : task;
        run.task = next;
        return next;
    }, [generationRuntime, runtimeKey]);

    const submitNodeTask = useCallback(<T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<T>, generation?: number) => {
        // 版本登记与取消控制器统一由 shared/generation-runtime 托管。
        const key = runtimeKey(nodeId);
        const { entry, controller } = generationRuntime.beginRun(key, id);
        const previousRun = nodeTaskRunsRef.current.get(nodeId);
        const run: CanvasNodeTaskRun = { id, controller, generation, runtimeVersion: entry.version, runtimeManaged: true, previousMedia: previousRun?.previousMedia };
        nodeTaskRunsRef.current.set(nodeId, run);
        nodeTaskRunsRef.current.set(`${nodeId}:${id}`, run);
        const submission = request(controller.signal, (backend = "account") => {
            run.backend = backend;
            taskSetNodes((prev) => prev.map((node) => node.id === nodeId && node.metadata?.clientTaskId === id ? { ...node, metadata: { ...node.metadata, taskBackend: backend } } : node));
        }).then((task) => {
            // 提交返回服务端任务 ID 后绑定到当前运行时版本，后续轮询复用同一轮生成。
            if (task.id) {
                generationRuntime.bindTaskId(key, entry.version, task.id);
                // 新任务入库后立即刷新活动任务列表，空闲期的低频轮询不会延迟感知。
                void queryClient.invalidateQueries({ queryKey: canvasActiveTasksQueryKey(projectId) });
            }
            return rememberNodeTask(nodeId, id, task);
        }, (error) => {
            const message = error instanceof Error ? error.message : "生成失败";
            generationRuntime.settle(key, entry.version, { status: "failed", taskId: id, error: message });
            if (!nodeTaskRunsRef.current.get(`${nodeId}:${id}`)?.task) rememberNodeTask(nodeId, id, { id, source: run.backend === "workflow" ? "workflow" : undefined, status: "failed", error: { message } });
            throw error;
        });
        run.submission = submission;
        void submission.finally(() => { delete run.submission; }).catch(() => undefined);
        return submission;
    }, [generationRuntime, projectId, queryClient, rememberNodeTask, runtimeKey, taskSetNodes]);

    const isNodeTaskActive = useCallback((nodeId: string, id?: string) => {
        const run = nodeTaskRunsRef.current.get(nodeId);
        if (!run) return true;
        if (run.id !== id || run.controller.signal.aborted) return false;
        if (run.runtimeManaged && run.runtimeVersion !== undefined && !generationRuntime.isCurrent(runtimeKey(nodeId), run.runtimeVersion)) return false;
        return true;
    }, [generationRuntime, runtimeKey]);

    const handleStopNode = useCallback(async (nodeId: string) => {
        const node = nodesRef.current.find((item) => item.id === nodeId);
        const id = nodeTaskRunsRef.current.get(nodeId)?.id || node?.metadata?.clientTaskId;
        if (!node || !id || node.metadata?.isBatchRoot || (node.metadata?.status !== "loading" && node.metadata?.status !== "stopping" && !nodeTaskRunsRef.current.get(nodeId)?.submission)) return;
        const kind = isCanvasImageNodeType(node.type) ? "image" : node.type === CanvasNodeType.Video ? "video" : node.type === CanvasNodeType.Audio ? "audio" : node.type === CanvasNodeType.Text ? "text" : null;
        if (!kind) return;
        const run: CanvasNodeTaskRun = nodeTaskRunsRef.current.get(nodeId) || { id, controller: new AbortController(), backend: node.metadata?.taskBackend };
        if (run.id !== id || run.stopping) return;
        nodeTaskRunsRef.current.set(nodeId, run);
        nodeTaskRunsRef.current.set(`${nodeId}:${id}`, run);
        run.stopping = true;
        const updateTaskNodes = (update: (items: CanvasNodeData[]) => CanvasNodeData[]) => {
            const apply = (items: CanvasNodeData[]) => items.some((item) => item.id === nodeId && item.metadata?.clientTaskId === id) ? update(items) : items;
            taskSetNodes(apply);
        };
        const root = nodesRef.current.find((item) => item.id === node.metadata?.batchRootId && item.metadata?.isBatchRoot && item.metadata.primaryImageId === nodeId && !(item.metadata.clientTaskId && item.metadata.taskId === item.metadata.clientTaskId && [NODE_STATUS_LOADING, "stopping"].includes(item.metadata.status || "")));
        updateTaskNodes((prev) => prev.map((item) => (item.id === nodeId && item.metadata?.clientTaskId === id) || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata?.taskId === root?.metadata?.taskId) ? { ...item, metadata: { ...item.metadata, status: "stopping", errorDetails: undefined } } : item));
        try {
            if (run.backend && kind !== "text") {
                if (kind !== "video" || run.backend === "workflow") await run.submission?.catch(() => undefined);
                const result = await stopCanvasTask(kind, id, run.backend === "workflow");
                if (!result.stopped) {
                    updateTaskNodes((prev) => prev.map((item) =>
                        ((item.id === nodeId && item.metadata?.clientTaskId === id)
                            || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata?.taskId === root?.metadata?.taskId))
                            && item.metadata?.status === "stopping"
                            ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, ...(item.id === nodeId && run.backend === "workflow" && run.task?.id ? { taskId: run.task.id } : {}) } }
                            : item,
                    ));
                    return;
                }
            }
            // 取消由 shared/generation-runtime 统一中止提交与轮询控制器并推进版本。
            generationRuntime.cancel(runtimeKey(nodeId));
            if (root) generationRuntime.cancel(runtimeKey(root.id));
            if (!run.runtimeManaged) run.controller.abort();
            setCanvasNodeTaskProgress(projectId, nodeId, null);
            updateTaskNodes((prev) => prev.map((item) => {
                const stoppingTarget = (item.id === nodeId && item.metadata?.clientTaskId === id && item.metadata?.status === "stopping")
                    || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata.taskId === root?.metadata?.taskId && item.metadata.status === "stopping");
                if (!stoppingTarget) return item;
                // 原地升成片中停止（含刷新后无内存 previousMedia 场景）：统一回滚至原样片，防止永久卡死「升成片中」。
                if (item.type === CanvasNodeType.Video && item.metadata?.videoDraftStage === "final_generating") {
                    const hasRecoverableDraft = Boolean(
                        run.previousMedia?.content ||
                            run.previousMedia?.storageKey ||
                            item.metadata.videoDraftSourceTaskId ||
                            item.metadata.mediaVersions?.some(
                                (version) =>
                                    version.id === item.metadata?.currentMediaVersionId &&
                                    (version.media.content || version.media.storageKey),
                            ),
                    );
                    if (hasRecoverableDraft) {
                        return {
                            ...item,
                            metadata: restoreVideoDraftAfterUpgradeFailure(item.metadata, "已停止生成成片", run.previousMedia),
                        };
                    }
                }
                const stoppedMetadata = {
                    ...item.metadata,
                    ...(item.metadata?.batchRootId ? { count: 1 } : {}),
                    status: "stopped" as const,
                    durationMs: Date.now() - (item.metadata?.startedAt || Date.now()),
                    errorDetails: undefined,
                };
                // 停止后恢复提交前被清空的旧媒体，保证用户仍能看到并可切换回原结果。
                const restored = restoreReplacedMedia(stoppedMetadata, run.previousMedia) ?? restoreMediaFromCurrentVersion(stoppedMetadata);
                return { ...item, metadata: restored || stoppedMetadata };
            }));
        } catch (error) {
            const errorDetails = error instanceof Error ? error.message : "停止失败，请重试停止";
            message.error(errorDetails);
            updateTaskNodes((prev) => prev.map((item) => (item.id === nodeId && item.metadata?.clientTaskId === id) || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata?.taskId === root?.metadata?.taskId && item.metadata.status === "stopping") ? { ...item, metadata: { ...item.metadata, errorDetails } } : item));
        } finally {
            run.stopping = false;
        }
    }, [generationRuntime, message, nodesRef, projectId, runtimeKey, taskSetNodes]);

    const { executeGeneration, upgradeVideoDraftInPlace, executeRetry, recomputeNode, executeImageAngle, executeImageLighting, executeImageEmotion, syncRunningCanvasTasks } = useCanvasGenerationExecutor({
        projectId,
        generationRuntime,
        nodesRef,
        connectionsRef,
        runningRequestRef,
        nodeTaskRunsRef,
        historyCommitTimerRef,
        setNodes: taskSetNodes,
        setConnections: taskSetConnections,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        setRunningNodeId,
        setAngleNodeId,
        setLightingNodeId,
        setEmotionNodeId,
        submitNodeTask,
        isNodeTaskActive,
        handleStopNode,
        rememberNodeTask,
        compositeEmotion: options?.compositeEmotion,
        bakeColorGrade: options?.bakeColorGrade,
    });

    // 运行中任务统一轮询：周期调用运行时同步入口（shared/generation-runtime 状态机/版本/ACK）。
    useEffect(() => {
        syncRunningCanvasTasks();
        const timer = window.setInterval(() => syncRunningCanvasTasks(), 1500);
        return () => window.clearInterval(timer);
    }, [syncRunningCanvasTasks]);

    return {
        rememberNodeTask,
        submitNodeTask,
        isNodeTaskActive,
        handleStopNode,
        executeGeneration,
        upgradeVideoDraftInPlace,
        executeRetry,
        recomputeNode,
        executeImageAngle,
        executeImageLighting,
        executeImageEmotion,
        syncRunningCanvasTasks,
    };
}

export type CanvasNodeTasksModel = ReturnType<typeof useCanvasNodeTasks>;
