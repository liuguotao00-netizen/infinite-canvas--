import { useCallback, useEffect, useRef, useState } from "react";
import { nanoid } from "nanoid";

import { generationFromConfig } from "@/shared/lib/asset-generation";
import { catalogVideoCapability } from "@/shared/lib/catalog-capability";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { metadataFromConfig } from "../../../lib/generation-contract";
import { createVideoProcessingService } from "../../../media/application/video-processing";
import type { VideoSegmentRequest } from "../../../media/application/video-segment";
import type { VideoFramePosition } from "../../../media/domain/video-frame";
import type { VideoDepthParams, VideoEnhanceParams } from "../../../media/domain/video-processing";
import type { CanvasVideoTask } from "../../../media/domain/video-task";
import { generationFailure, generationPrompt } from "../../../generation/domain/batch";
import { applyCanvasVideoTaskUpdate, applyGenerationTaskResultToNodes } from "../../canvas-generation-task-sync";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { useCanvasNodeTaskProgress } from "./use-canvas-generation-store";
import type { CanvasSession } from "./use-canvas-editor";
import type { CanvasNodeTasksModel } from "./use-canvas-node-tasks";
import type { CanvasPageState } from "./use-canvas-page-state";

type VideoActionsDeps = Pick<CanvasPageState,
    | "message"
    | "effectiveConfig"
    | "nodes"
    | "nodesRef"
    | "connectionsRef"
    | "setNodes"
    | "setConnections"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setDialogNodeId"
    | "generationRuntime"
    | "projectId"
>;

type NodeTasksPort = Pick<CanvasNodeTasksModel, "submitNodeTask" | "isNodeTaskActive" | "handleStopNode" | "executeRetry">;

function errorDetail(error: unknown, fallback: string) {
    return error instanceof Error && error.message ? error.message : fallback;
}

function isAbortError(error: unknown, signal: AbortSignal) {
    return signal.aborted || (error instanceof DOMException && error.name === "AbortError") || (error instanceof Error && error.name === "AbortError");
}

/** 视频截帧/参考片段/增强/深度的页面动作编排：应用服务负责规划与端口调用，这里只做会话状态与任务面板同步。 */
export function useCanvasVideoActions(page: VideoActionsDeps, session: CanvasSession, nodeTasks: NodeTasksPort) {
    const { message, effectiveConfig, nodes, nodesRef, connectionsRef, setNodes, setConnections, setSelectedNodeIds, setSelectedConnectionId, setDialogNodeId, generationRuntime, projectId } = page;
    const [task, setTask] = useState<CanvasVideoTask | null>(null);
    const controllerRef = useRef<AbortController | null>(null);
    const retryRef = useRef<(() => void) | null>(null);
    const busyRef = useRef(false);
    const lifetimeRef = useRef(0);

    useEffect(() => {
        lifetimeRef.current += 1;
        return () => {
            lifetimeRef.current += 1;
            controllerRef.current?.abort(new DOMException("画布已关闭", "AbortError"));
        };
    }, [projectId]);

    useEffect(() => {
        const abort = () => controllerRef.current?.abort(new DOMException("画布已关闭", "AbortError"));
        session.signal.addEventListener("abort", abort);
        return () => session.signal.removeEventListener("abort", abort);
    }, [session.signal]);

    const activeProcessingNodeId = task && (task.kind === "enhance" || task.kind === "depth") ? (task.nodeId ?? "") : "";
    const transientTaskProgress = useCanvasNodeTaskProgress(projectId, activeProcessingNodeId);

    // 处理任务完成后与节点真实状态同步，不伪造成功；运行中进度优先读取纯内存瞬态进度。
    useEffect(() => {
        setTask((current) => {
            if (!current || (current.kind !== "enhance" && current.kind !== "depth") || !current.nodeId) return current;
            const node = nodes.find((item) => item.id === current.nodeId);
            if (!node) return current;
            const status = node.metadata?.status;
            const progress = Math.max(
                0,
                Math.min(100, Math.round(transientTaskProgress ?? (status === "success" ? 100 : current.progress))),
            );
            if (status === "success" && current.status !== "succeeded") {
                return { ...current, status: "succeeded", progress: 100, resultIds: [node.id], detail: "处理完成，结果已保存为新视频节点" };
            }
            if (status === "error" && current.status !== "failed") {
                return { ...current, status: "failed", progress, detail: node.metadata?.errorDetails || "视频处理失败" };
            }
            if (status === "stopped" && current.status !== "cancelled") {
                return { ...current, status: "cancelled", detail: "任务已取消" };
            }
            if (status === "stopping" && current.status !== "cancelling") return { ...current, status: "cancelling" };
            if (status === "loading" && current.status === "cancelling") return { ...current, status: "running" };
            if ((status === "loading" || status === "stopping") && progress !== current.progress) return { ...current, progress };
            return current;
        });
    }, [nodes, transientTaskProgress]);

    const startController = useCallback((taskId: string, initial: Omit<CanvasVideoTask, "id" | "status" | "progress" | "resultIds">) => {
        if (busyRef.current) {
            message.info("已有视频任务正在执行，请稍候或取消后再试");
            return null;
        }
        const controller = new AbortController();
        controllerRef.current = controller;
        busyRef.current = true;
        const lifetime = lifetimeRef.current;
        setTask({ ...initial, id: taskId, status: "running", progress: 5, resultIds: [] });
        return { controller, lifetime };
    }, [message]);

    const finishController = useCallback((controller: AbortController) => {
        busyRef.current = false;
        if (controllerRef.current === controller) controllerRef.current = null;
    }, []);

    const updateTask = useCallback((taskId: string, patch: Partial<CanvasVideoTask>) => {
        setTask((current) => (current?.id === taskId ? { ...current, ...patch } : current));
    }, []);

    const runFrames = useCallback(async (sourceNodeId: string, request: { timesMs?: number[]; position?: VideoFramePosition; currentTimeMs?: number }) => {
        const source = nodesRef.current.find((node) => node.id === sourceNodeId);
        if (!source) return message.error("找不到源视频节点");
        const taskId = nanoid();
        const started = startController(taskId, { kind: "frames", title: source.title || "视频", sourceNodeId });
        if (!started) return;
        retryRef.current = () => void runFrames(sourceNodeId, request);
        try {
            const onProgress = (progress: { phase: "capturing" | "uploading"; completed: number; total: number }) => {
                if (started.lifetime !== lifetimeRef.current || started.controller.signal.aborted) return;
                const percent = progress.phase === "capturing" ? 30 : 30 + Math.round((60 * progress.completed) / Math.max(1, progress.total));
                updateTask(taskId, { progress: Math.min(95, percent), detail: progress.phase === "capturing" ? "正在截取画面" : "正在保存画面" });
            };
            const options = { signal: started.controller.signal, onProgress };
            const result = request.timesMs
                ? await session.videoFrames.extractFrames(source, request.timesMs, options)
                : await session.videoFrames.captureFrame(source, request.position!, { ...options, currentTimeMs: request.currentTimeMs });
            if (started.lifetime !== lifetimeRef.current) return;
            if (result.durationMs && result.durationMs !== source.metadata?.durationMs) {
                session.editor.patchNodeMetadata(source.id, { durationMs: result.durationMs }, { requireSource: { storageKey: source.metadata?.storageKey, content: source.metadata?.content } });
            }
            setSelectedNodeIds(new Set(result.nodeIds));
            setSelectedConnectionId(null);
            updateTask(taskId, { status: "succeeded", progress: 100, resultIds: result.nodeIds, detail: result.detail });
            if (result.failures.length) message.warning(result.detail);
            else message.success(request.timesMs ? result.detail : "已生成图片节点");
        } catch (error) {
            if (started.lifetime !== lifetimeRef.current) return;
            const cancelled = isAbortError(error, started.controller.signal);
            const detail = cancelled ? "已取消画面提取" : errorDetail(error, "画面提取失败");
            updateTask(taskId, { status: cancelled ? "cancelled" : "failed", detail });
            if (!cancelled) message.error(detail);
        } finally {
            finishController(started.controller);
        }
    }, [finishController, message, nodesRef, session, setSelectedConnectionId, setSelectedNodeIds, startController, updateTask]);

    const runSegment = useCallback(async (sourceNodeId: string, request: VideoSegmentRequest) => {
        const source = nodesRef.current.find((node) => node.id === sourceNodeId);
        if (!source) return message.error("找不到源视频节点");
        const taskId = nanoid();
        const started = startController(taskId, { kind: "segment", title: source.title || "视频", sourceNodeId });
        if (!started) return;
        retryRef.current = () => void runSegment(sourceNodeId, request);
        try {
            const result = await session.videoSegment.createSegment(source, effectiveConfig, request, {
                signal: started.controller.signal,
                onProgress: (progress) => {
                    if (started.lifetime !== lifetimeRef.current || started.controller.signal.aborted) return;
                    const labels = { loading: "准备裁剪", reading: "读取视频", encoding: "裁剪片段", uploading: "保存片段" };
                    updateTask(taskId, { progress: Math.max(5, Math.min(95, Math.round(progress.percent))), detail: labels[progress.phase] });
                },
            });
            if (started.lifetime !== lifetimeRef.current) return;
            setSelectedNodeIds(new Set([result.targetNodeId]));
            setSelectedConnectionId(null);
            updateTask(taskId, { status: "succeeded", progress: 100, resultIds: [result.clipNodeId, result.targetNodeId], detail: result.detail });
            message.success(result.detail);
        } catch (error) {
            if (started.lifetime !== lifetimeRef.current) return;
            const cancelled = isAbortError(error, started.controller.signal);
            const detail = cancelled ? "已取消截取参考片段" : errorDetail(error, "截取参考片段失败");
            updateTask(taskId, { status: cancelled ? "cancelled" : "failed", detail });
            if (!cancelled) message.error(detail);
        } finally {
            finishController(started.controller);
        }
    }, [effectiveConfig, finishController, message, nodesRef, session, setSelectedConnectionId, setSelectedNodeIds, startController, updateTask]);

    const runProcessing = useCallback(async (sourceNodeId: string, request: { operation: "enhance"; params: VideoEnhanceParams } | { operation: "depth"; params: VideoDepthParams }) => {
        const source = nodesRef.current.find((node) => node.id === sourceNodeId);
        if (!source) return message.error("找不到源视频节点");
        const taskId = nanoid();
        const kind = request.operation;
        const started = startController(taskId, { kind, title: source.title || "视频", sourceNodeId });
        if (!started) return;
        let createdNodeId: string | undefined;
        const fallbackRetry = () => {
            const node = createdNodeId ? nodesRef.current.find((item) => item.id === createdNodeId) : undefined;
            if (node && (node.metadata?.status === "error" || node.metadata?.status === "stopped")) void nodeTasks.executeRetry(node);
            else void runProcessing(sourceNodeId, request);
        };
        retryRef.current = fallbackRetry;
        const startedAtRef = { current: Date.now() };
        try {
            const service = createVideoProcessingService({
                readCurrentNode: (nodeId) => nodesRef.current.find((node) => node.id === nodeId),
                newTaskId: () => `client_video_task_${nanoid()}`,
                createResultNode: (origin, plan, identity) => {
                    const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Video];
                    const metadata = metadataFromConfig("video", plan.prompt, plan.config);
                    return {
                        id: nanoid(),
                        type: CanvasNodeType.Video,
                        title: `${origin.title || "视频"} · ${plan.titleSuffix}`,
                        position: { x: origin.position.x + origin.width + 96, y: origin.position.y },
                        width: spec.width,
                        height: spec.height,
                        metadata: {
                            ...metadata,
                            generationMode: "video",
                            prompt: plan.prompt,
                            composerContent: plan.prompt,
                            status: "loading",
                            model: plan.model,
                            ...(plan.config.videoChannelId ? { channelId: plan.config.videoChannelId } : {}),
                            vquality: plan.operation === "enhance" ? plan.params.resolution : "",
                            seconds: String(plan.seconds),
                            mode: plan.operation,
                            videoEditOperation: plan.operation,
                            ...(plan.operation === "enhance" ? { videoEnhance: plan.metadata } : { videoDepth: plan.metadata }),
                            startedAt: identity.startedAt,
                            clientTaskId: identity.clientTaskId,
                            taskId: identity.clientTaskId,
                        },
                    };
                },
                commitDerived: (origin, children) => session.editor.appendDerived(origin, children),
                submit: async (input) => {
                    input.signal.throwIfAborted();
                    const clientTaskId = input.node.metadata?.clientTaskId || "";
                    const startedAt = input.node.metadata?.startedAt || startedAtRef.current;
                    const task = await nodeTasks.submitNodeTask(input.node.id, clientTaskId, (signal, onServerTask) =>
                        session.submitVideoProcessing({
                            config: input.config,
                            plan: input.plan,
                            projectId,
                            nodeId: input.node.id,
                            clientTaskId,
                            signal,
                            onServerTask,
                        }),
                    );
                    if (!nodeTasks.isNodeTaskActive(input.node.id, clientTaskId)) return;
                    const generation = generationFromConfig(input.plan.config, Date.now() - startedAt);
                    await applyGenerationTaskResultToNodes({
                        runtime: generationRuntime,
                        nodeId: input.node.id,
                        canvasId: projectId,
                        task,
                        kind: "video",
                        generation,
                        nodesRef,
                        setNodes,
                        connectionsRef,
                        setConnections,
                        commitNodes: (items, ready) => nodeTasks.isNodeTaskActive(input.node.id, clientTaskId)
                            ? applyCanvasVideoTaskUpdate(items, input.node.id, ready, input.plan.config, startedAt, { width: input.node.width, height: input.node.height }, clientTaskId, undefined, projectId)
                            : items,
                    });
                },
                fail: (nodeId, clientTaskId, error) => {
                    const detail = errorDetail(error, "视频处理任务提交失败");
                    setNodes((prev) => prev.map((item) => item.id === nodeId && item.metadata?.clientTaskId === clientTaskId
                        ? { ...item, metadata: { ...item.metadata, status: "error", errorDetails: detail, generationFailure: generationFailure(error, generationPrompt(item.metadata)) } }
                        : item));
                },
            });
            const result = await service.run(source, request, effectiveConfig, {
                signal: started.controller.signal,
                onNodeCreated: (nodeId) => {
                    createdNodeId = nodeId;
                    setSelectedNodeIds(new Set([nodeId]));
                    setSelectedConnectionId(null);
                    updateTask(taskId, { nodeId, progress: 15, detail: "结果节点已创建，正在提交任务" });
                },
            });
            if (started.lifetime !== lifetimeRef.current) return;
            createdNodeId = result.nodeId;
            updateTask(taskId, { nodeId: result.nodeId, progress: 25, detail: "任务已提交，正在后台处理" });
        } catch (error) {
            if (started.lifetime !== lifetimeRef.current) return;
            const cancelled = isAbortError(error, started.controller.signal);
            const detail = cancelled ? "已取消视频处理" : errorDetail(error, kind === "enhance" ? "画质增强失败" : "相对深度处理失败");
            updateTask(taskId, { status: cancelled ? "cancelled" : "failed", detail });
            if (!cancelled) message.error(detail);
        } finally {
            finishController(started.controller);
        }
    }, [effectiveConfig, finishController, generationRuntime, message, nodeTasks, nodesRef, projectId, session, setConnections, setNodes, setSelectedConnectionId, setSelectedNodeIds, startController, updateTask]);

    const extractFrames = useCallback((nodeId: string, timesMs: number[]) => runFrames(nodeId, { timesMs }), [runFrames]);
    const captureFrame = useCallback((nodeId: string, position: VideoFramePosition, currentTimeMs?: number) => runFrames(nodeId, { position, currentTimeMs }), [runFrames]);
    const createSegment = useCallback((nodeId: string, request: VideoSegmentRequest) => runSegment(nodeId, request), [runSegment]);
    const enhanceVideo = useCallback((nodeId: string, params: VideoEnhanceParams) => runProcessing(nodeId, { operation: "enhance", params }), [runProcessing]);
    const depthVideo = useCallback((nodeId: string, params: VideoDepthParams) => runProcessing(nodeId, { operation: "depth", params }), [runProcessing]);

    /** 一键延长视频：自动提取源视频尾帧图片节点，在其右侧创建已绑定首帧的下游视频节点并展开输入栏。 */
    const extendVideo = useCallback(async (sourceNodeId: string) => {
        const source = nodesRef.current.find((node) => node.id === sourceNodeId);
        if (!source) return message.error("找不到源视频节点");
        if (source.metadata?.locked) return message.warning("节点已锁定，无法延长视频");
        const targetModel = source.metadata?.model || effectiveConfig.videoModel || effectiveConfig.model;
        const videoCapability = targetModel ? catalogVideoCapability(effectiveConfig, targetModel, effectiveConfig.videoChannelId) : undefined;
        const supportsNativeExtend = Boolean(videoCapability?.operations?.includes("extend"));
        if (supportsNativeExtend) {
            const nextVideoId = nanoid();
            const videoSize = NODE_DEFAULT_SIZE[CanvasNodeType.Video];
            const nextVideoNode: CanvasNodeData = {
                id: nextVideoId,
                type: CanvasNodeType.Video,
                title: `${source.title || "视频"} · 延长`,
                position: { x: source.position.x + source.width + 96, y: source.position.y },
                width: source.width || videoSize.width,
                height: source.height || videoSize.height,
                metadata: {
                    content: "",
                    status: "idle",
                    mode: "extend",
                    prompt: source.metadata?.prompt || source.metadata?.composerContent || "",
                    composerContent: source.metadata?.composerContent || source.metadata?.prompt || "",
                    model: targetModel,
                    vquality: source.metadata?.vquality || effectiveConfig.vquality,
                    size: source.metadata?.size || effectiveConfig.videoSize,
                    seconds: source.metadata?.seconds,
                    manualTitle: true,
                },
            };
            session.editor.appendDerived(source, [nextVideoNode]);
            setSelectedNodeIds(new Set([nextVideoId]));
            setSelectedConnectionId(null);
            setDialogNodeId(nextVideoId);
            message.success("已创建原生视频延长节点，请确认提示词后生成");
            return;
        }
        const taskId = nanoid();
        const started = startController(taskId, { kind: "frames", title: `${source.title || "视频"} · 延长`, sourceNodeId });
        if (!started) return;
        retryRef.current = () => void extendVideo(sourceNodeId);
        try {
            updateTask(taskId, { progress: 25, detail: "正在提取尾帧用于续写" });
            const result = await session.videoFrames.captureFrame(source, "last", { signal: started.controller.signal });
            if (started.lifetime !== lifetimeRef.current) return;
            const lastFrameId = result.nodeIds[0];
            if (!lastFrameId) throw new Error("未提取到可用尾帧");
            const lastFrameNode = nodesRef.current.find((item) => item.id === lastFrameId);
            const nextVideoId = nanoid();
            const videoSize = NODE_DEFAULT_SIZE[CanvasNodeType.Video];
            const anchor = lastFrameNode ?? source;
            const nextVideoNode: CanvasNodeData = {
                id: nextVideoId,
                type: CanvasNodeType.Video,
                title: `${source.title || "视频"} · 续写`,
                position: { x: anchor.position.x + anchor.width + 96, y: anchor.position.y },
                width: source.width || videoSize.width,
                height: source.height || videoSize.height,
                metadata: {
                    content: "",
                    status: "idle",
                    prompt: source.metadata?.prompt || source.metadata?.composerContent || "",
                    composerContent: source.metadata?.composerContent || source.metadata?.prompt || "",
                    model: source.metadata?.model || effectiveConfig.videoModel || effectiveConfig.model,
                    vquality: source.metadata?.vquality || effectiveConfig.vquality,
                    size: source.metadata?.size || effectiveConfig.videoSize,
                    seconds: source.metadata?.seconds,
                    firstFrameNodeId: lastFrameId,
                    manualTitle: true,
                },
            };
            if (lastFrameNode) {
                session.editor.appendDerived(lastFrameNode, [nextVideoNode]);
            } else {
                setNodes((prev) => [...prev, nextVideoNode]);
                setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: lastFrameId, toNodeId: nextVideoId }]);
            }
            setSelectedNodeIds(new Set([nextVideoId]));
            setSelectedConnectionId(null);
            setDialogNodeId(nextVideoId);
            updateTask(taskId, { status: "succeeded", progress: 100, resultIds: [nextVideoId], detail: "已提取尾帧并创建续写视频节点" });
        } catch (error) {
            if (started.lifetime !== lifetimeRef.current) return;
            if (isAbortError(error, started.controller.signal)) {
                updateTask(taskId, { status: "cancelled", detail: "已取消延长视频" });
                return;
            }
            const detail = errorDetail(error, "延长视频准备失败");
            updateTask(taskId, { status: "failed", detail });
            message.error(detail);
        } finally {
            finishController(started.controller);
        }
    }, [effectiveConfig.model, effectiveConfig.videoModel, effectiveConfig.videoSeconds, effectiveConfig.videoSize, effectiveConfig.vquality, finishController, message, nodesRef, session, setConnections, setDialogNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds, startController, updateTask]);

    const downloadSubtitles = useCallback(async (node: CanvasNodeData) => {
        try {
            await session.media.downloadSubtitles(node);
            message.success("已下载字幕 SRT 文件");
        } catch (error) {
            message.error(errorDetail(error, "下载字幕失败"));
        }
    }, [message, session.media]);

    const cancelTask = useCallback(() => {
        if (!task || (task.status !== "running" && task.status !== "cancelling")) return;
        if ((task.kind === "enhance" || task.kind === "depth") && task.nodeId) {
            updateTask(task.id, { status: "cancelling", detail: "正在停止任务" });
            controllerRef.current?.abort(new DOMException("已取消视频任务", "AbortError"));
            void nodeTasks.handleStopNode(task.nodeId);
            return;
        }
        updateTask(task.id, { status: "cancelling", detail: "正在取消" });
        controllerRef.current?.abort(new DOMException("已取消视频任务", "AbortError"));
    }, [nodeTasks, task, updateTask]);

    const retryTask = useCallback(() => {
        if (task?.status === "running" || task?.status === "cancelling") return;
        retryRef.current?.();
    }, [task]);

    const dismissTask = useCallback(() => {
        if (task?.status === "running" || task?.status === "cancelling") return;
        setTask(null);
    }, [task]);

    return {
        task,
        extractFrames,
        captureFrame,
        createSegment,
        enhanceVideo,
        depthVideo,
        extendVideo,
        downloadSubtitles,
        cancelTask,
        retryTask,
        dismissTask,
    };
}

export type CanvasVideoActionsModel = ReturnType<typeof useCanvasVideoActions>;
