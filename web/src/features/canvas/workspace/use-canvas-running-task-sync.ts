import type { CanvasImageTask } from "@/shared/api/image";
import { useCallback } from "react";
import type { Dispatch, SetStateAction } from "react";

import { generationFromConfig } from "@/shared/lib/asset-generation";
import { pollCanvasAudioTaskStatus, type CanvasAudioTask } from "@/shared/api/audio";
import { getGenerationTask } from "@/shared/api/generation-task/generation-task";
import { pollCanvasImageTaskStatus } from "@/shared/runtime-bridge";
import { pollVideoGenerationTaskStatus, type VideoResponse } from "@/shared/api/video";
import { getWorkflowTask, isWorkflowTaskId } from "@/shared/api/workflow-generation";
import type { GenerationRuntimeRegistry, GenerationTaskPollPort } from "@/shared/generation-runtime";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";

import {
    applyCanvasAudioTaskUpdate,
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    applyCanvasVideoTaskUpdate,
    applyGenerationTaskResultPort,
    buildGenerationConfig,
    canvasTaskHasMedia,
    canvasVideoTaskFromMetadata,
    canvasVideoTaskId,
    restoreVideoDraftAfterUpgradeFailure,
    shouldReportGenerationTaskPersistError,
    workflowAudioTask,
    workflowImageTask,
    workflowVideoTask,
    type CanvasNodeTaskRun,
} from "./canvas-generation-task-sync";
import { compositeEmotionTaskResult, type CompositeEmotionPort } from "./canvas-image-emotion";
import { isCanvasImageNodeType } from "./utils/canvas-panorama";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_ERROR = "error" as const;

/** 画布轮询终态落盘适配：落盘失败抛出给运行时结算 error，同时按原行为通知节点错误。 */
async function applyPolledTaskResult<T extends { id: string; status?: string }>(
    input: Parameters<typeof applyGenerationTaskResultPort<T>>[0] & { onError?: (error: unknown) => void },
) {
    try {
        return await applyGenerationTaskResultPort(input);
    } catch (error) {
        input.onError?.(error);
        throw error;
    }
}

type CanvasRunningTaskSyncInput = {
    projectId: string;
    /** 页面唯一 shared/generation-runtime 实例（与提交执行器共用版本登记/取消/ACK）。 */
    generationRuntime: GenerationRuntimeRegistry;
    effectiveConfig: AiConfig;
    isAiConfigReady: (config: AiConfig, model: string) => boolean;
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    nodeTaskRunsRef: { current: Map<string, CanvasNodeTaskRun> };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    handleStopNode: (nodeId: string) => Promise<void>;
    isNodeTaskActive: (nodeId: string, id?: string) => boolean;
    rememberNodeTask: <T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string }>(nodeId: string, id: string | undefined, task: T) => T;
    compositeEmotion?: CompositeEmotionPort;
};

type CanvasTaskLike = (CanvasImageTask | CanvasAudioTask | VideoResponse) & { status?: string; id: string; error?: unknown };

/**
 * 画布进行中任务的轮询同步（纯端口适配器）：
 * - 轮询去重、版本登记、取消控制器、终态结算与幂等 ACK 全部由 shared/generation-runtime 托管；
 * - 本 Hook 只负责把画布节点状态映射为任务轮询端口，并把终态结果写回画布节点；
 * - 无独立版本号/状态机/轮询控制器表/ACK 逻辑。
 */
export function useCanvasRunningTaskSync(input: CanvasRunningTaskSyncInput) {
    const {
        projectId,
        generationRuntime: runtime,
        effectiveConfig,
        isAiConfigReady,
        nodesRef,
        connectionsRef,
        nodeTaskRunsRef,
        setNodes,
        setConnections,
        handleStopNode,
        isNodeTaskActive,
        rememberNodeTask,
        compositeEmotion,
    } = input;

    const shouldDeferCanvasTaskPoll = useCallback((nodeId: string) => {
        const run = nodeTaskRunsRef.current.get(nodeId);
        return Boolean(run?.submission || run?.preparing);
    }, [nodeTaskRunsRef]);

    const pollNodeTask = useCallback(
        async <T extends CanvasTaskLike>(options: {
            nodeId: string;
            taskId: string;
            rememberId?: string;
            isActive: () => boolean;
            taskPort: GenerationTaskPollPort<void, T>;
            apply: (task: T, signal: AbortSignal) => Promise<"applied" | "failed" | "aborted">;
            onPollError?: (error: string) => void;
        }) => {
            const { nodeId, taskId, taskPort, apply, onPollError } = options;
            const runtimeKey = `${projectId}:${nodeId}`;
            const entry = runtime.track(runtimeKey, taskId);
            const wrappedPort: GenerationTaskPollPort<void, T> = {
                poll: async (request, signal) => {
                    const task = await taskPort.poll(request, signal);
                    if (!signal.aborted && runtime.isCurrent(runtimeKey, entry.version)) {
                        rememberNodeTask(nodeId, options.rememberId ?? nodeId, task);
                    }
                    return task;
                },
                status: taskPort.status,
            };
            const outcome = await runtime.pollOnce<void, T>({
                key: runtimeKey,
                taskId,
                request: undefined,
                taskPort: wrappedPort,
                effectKey: `${taskId}:${nodeId}`,
                onResult: async (task, current, signal) => {
                    if (!runtime.isCurrent(runtimeKey, current.version)) return;
                    if (!options.isActive()) return;
                    await apply(task, signal);
                },
            });
            if (outcome.status === "error" && outcome.error) onPollError?.(outcome.error);
        },
        [projectId, rememberNodeTask, runtime],
    );

    const syncRunningCanvasTasks = useCallback(() => {
        nodesRef.current.filter((node) => node.metadata?.status === "stopping" && !node.metadata.errorDetails).forEach((node) => { void handleStopNode(node.id); });

        // 视频任务
        nodesRef.current.filter((node) => node.type === CanvasNodeType.Video && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && canvasVideoTaskId(node.metadata)).forEach((node) => {
            if (shouldDeferCanvasTaskPoll(node.id)) return;
            const taskId = canvasVideoTaskId(node.metadata);
            if (!taskId || runtime.isPolling(`${projectId}:${node.id}`)) return;
            const workflowTask = node.metadata?.taskBackend === "workflow" || isWorkflowTaskId(taskId);
            const generationConfig = buildGenerationConfig(effectiveConfig, node, "video");
            const generation = generationFromConfig(generationConfig, Date.now() - (node.metadata?.startedAt || Date.now()));
            if (!workflowTask && !isAiConfigReady(generationConfig, generationConfig.model)) return;
            void pollNodeTask<VideoResponse>({
                nodeId: node.id,
                taskId,
                rememberId: node.metadata?.clientTaskId,
                isActive: () => isNodeTaskActive(node.id, node.metadata?.clientTaskId),
                taskPort: {
                    poll: (_request, signal) => workflowTask
                        ? getWorkflowTask(taskId, signal).then((task) => workflowVideoTask(task))
                        : pollVideoGenerationTaskStatus(generationConfig, canvasVideoTaskFromMetadata(node.metadata), signal),
                    status: (task) => task.status,
                },
                apply: (task, signal) => applyPolledTaskResult({
                    nodeId: node.id,
                    canvasId: projectId,
                    task,
                    kind: "video",
                    generation,
                    signal,
                    nodesRef,
                    setNodes,
                    connectionsRef,
                    setConnections,
                    onError: (error) => {
                        if (!shouldReportGenerationTaskPersistError(error)) return;
                        const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                        setNodes((prev) =>
                            prev.map((item) => {
                                if (item.id !== node.id) return item;
                                if (item.metadata?.videoDraftStage === "final_generating") {
                                    return {
                                        ...item,
                                        metadata: restoreVideoDraftAfterUpgradeFailure(
                                            item.metadata,
                                            errorDetails,
                                            nodeTaskRunsRef.current.get(node.id)?.previousMedia,
                                        ),
                                    };
                                }
                                return { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } };
                            }),
                        );
                    },
                    commitNodes: (nodes, ready) => applyCanvasVideoTaskUpdate(nodes, node.id, ready, generationConfig, node.metadata?.startedAt || Date.now(), { width: node.width, height: node.height }, node.metadata?.clientTaskId, nodeTaskRunsRef.current.get(node.id)?.previousMedia, projectId),
                }),
            });
        });

        // 图片任务
        nodesRef.current.filter((node) => isCanvasImageNodeType(node.type) && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && node.metadata.taskId).forEach((node) => {
            if (shouldDeferCanvasTaskPoll(node.id)) return;
            if (!node.metadata?.taskId || runtime.isPolling(`${projectId}:${node.id}`)) return;
            const imageTaskId = node.metadata.taskId;
            const workflowTask = node.metadata.taskBackend === "workflow" || isWorkflowTaskId(imageTaskId);
            const generationConfig = buildGenerationConfig(effectiveConfig, node, "image");
            const generation = generationFromConfig(generationConfig, Date.now() - (node.metadata?.startedAt || Date.now()));
            const activeCheck = () => Boolean(node.metadata?.isBatchRoot) || isNodeTaskActive(node.id, node.metadata?.clientTaskId);
            void pollNodeTask<CanvasImageTask>({
                nodeId: node.id,
                taskId: imageTaskId,
                rememberId: node.metadata?.clientTaskId || imageTaskId,
                isActive: activeCheck,
                taskPort: {
                    poll: (_request, signal) => workflowTask
                        ? getWorkflowTask(imageTaskId, signal).then((task) => workflowImageTask(task, generation))
                        : pollCanvasImageTaskStatus(imageTaskId, signal, generation).then(async (task) => {
                            // 共享物化端口仅返回媒体投影；只在失败终态补读服务端判定，保留原物化/算力刷新路径。
                            if (task.status !== "failed") return task;
                            const facts = await getGenerationTask(imageTaskId, signal).then(({ task }) => task.canRecoverMedia ? undefined : task.taskFacts).catch(() => undefined);
                            return { ...task, taskFacts: facts };
                        }),
                    status: (task) => task.status,
                },
                apply: async (task, signal) => {
                    let readyTask = task;
                    const emotionEdit = node.metadata?.portraitEmotionEdit;
                    if (emotionEdit && compositeEmotion && canvasTaskHasMedia(task, "image")) {
                        const sourceNode = nodesRef.current.find((item) => item.id === emotionEdit.sourceNodeId);
                        readyTask = await compositeEmotionTaskResult({
                            sourceNode,
                            emotionEdit,
                            task,
                            compositeEmotion,
                            signal,
                        });
                    }
                    return applyPolledTaskResult({
                        nodeId: node.id,
                        canvasId: projectId,
                        task: readyTask,
                        kind: "image",
                        generation,
                        signal,
                        nodesRef,
                        setNodes,
                        connectionsRef,
                        setConnections,
                        onError: (error) => {
                            if (!shouldReportGenerationTaskPersistError(error)) return;
                            const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                            setNodes((prev) => prev.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item));
                        },
                        commitNodes: (nodes, ready) => applyCanvasImageTaskUpdate(nodes, node.id, ready, node.metadata?.startedAt || Date.now(), { width: node.width, height: node.height }, node.metadata?.clientTaskId, nodeTaskRunsRef.current.get(node.id)?.previousMedia, projectId),
                        commitConnections: (connections, ready) => node.metadata?.isBatchRoot || isNodeTaskActive(node.id, node.metadata?.clientTaskId) ? applyCanvasImageTaskConnections(connections, node.id, ready, node.metadata?.batchRootId) : connections,
                    });
                },
                onPollError: (message) => {
                    if (!message.includes("生成") && !message.includes("素材") && !message.includes("存储")) return;
                    setNodes((prev) => prev.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails: message } } : item));
                },
            });
        });

        // 音频任务
        nodesRef.current.filter((node) => node.type === CanvasNodeType.Audio && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && node.metadata.taskId).forEach((node) => {
            if (shouldDeferCanvasTaskPoll(node.id)) return;
            if (!node.metadata?.taskId || runtime.isPolling(`${projectId}:${node.id}`)) return;
            const audioTaskId = node.metadata.taskId;
            const workflowTask = node.metadata.taskBackend === "workflow" || isWorkflowTaskId(audioTaskId);
            const generationConfig = buildGenerationConfig(effectiveConfig, node, "audio");
            const generation = generationFromConfig(generationConfig, Date.now() - (node.metadata?.startedAt || Date.now()));
            void pollNodeTask<CanvasAudioTask>({
                nodeId: node.id,
                taskId: audioTaskId,
                rememberId: node.metadata?.clientTaskId,
                isActive: () => isNodeTaskActive(node.id, node.metadata?.clientTaskId),
                taskPort: {
                    poll: (_request, signal) => workflowTask
                        ? getWorkflowTask(audioTaskId, signal).then((task) => workflowAudioTask(task))
                        : pollCanvasAudioTaskStatus(audioTaskId, signal),
                    status: (task) => task.status,
                },
                apply: (task, signal) => applyPolledTaskResult({
                    nodeId: node.id,
                    canvasId: projectId,
                    task,
                    kind: "audio",
                    generation,
                    signal,
                    nodesRef,
                    setNodes,
                    connectionsRef,
                    setConnections,
                    onError: (error) => {
                        if (!shouldReportGenerationTaskPersistError(error)) return;
                        const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                        setNodes((prev) => prev.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item));
                    },
                    commitNodes: (nodes, ready) => applyCanvasAudioTaskUpdate(nodes, node.id, ready, node.metadata?.startedAt || Date.now(), node.metadata?.clientTaskId, nodeTaskRunsRef.current.get(node.id)?.previousMedia, projectId),
                }),
            });
        });
    }, [effectiveConfig, handleStopNode, isAiConfigReady, isNodeTaskActive, nodeTaskRunsRef, nodesRef, pollNodeTask, projectId, runtime, setConnections, setNodes, shouldDeferCanvasTaskPoll]);

    return syncRunningCanvasTasks;
}
