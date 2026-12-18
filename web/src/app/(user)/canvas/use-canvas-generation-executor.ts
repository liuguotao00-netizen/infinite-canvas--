"use client";

import { useCallback, type Dispatch, type SetStateAction } from "react";
import { App } from "antd";
import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { imageLayerDecomposition } from "@/lib/catalog-capability";
import { canGenerateMediaInPlace } from "@/lib/canvas/canvas-generation-layout";
import { mediaVersionFieldsBeforeReplace } from "@/lib/canvas/canvas-media-versions";
import { missingNodeGenerationSpec } from "@/lib/canvas/generation-contract";
import { generationFromConfig } from "@/lib/asset-generation";
import { catalogImageProfile } from "@/lib/model-image-capability";
import { pollCanvasAudioTaskStatus, type CanvasAudioTask } from "@/services/api/audio";
import { pollCanvasImageTaskStatus, type CanvasImageTask } from "@/services/api/image";
import { pollVideoGenerationTaskStatus, type VideoResponse } from "@/services/api/video";
import { getGenerationTask, recoverGenerationTaskMedia } from "@/services/api/generation-task";
import { getWorkflowTask, isWorkflowTaskId } from "@/services/api/workflow-generation";
import { useConfigStore, useEffectiveConfig, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { buildNodeGenerationContext, hydrateNodeGenerationContext, type NodeGenerationContext } from "./components/canvas-node-generation";
import type { CanvasImageAngleParams } from "./components/canvas-node-angle-dialog";
import type { CanvasImageMaskEditPayload } from "./components/canvas-node-mask-edit-dialog";
import type { CanvasNodeGenerationMode } from "./components/canvas-node-prompt-panel";
import {
    executeImageAngle as runImageAngle,
    executeImageGeneration,
    executeImageMaskEdit as runImageMaskEdit,
    executeImageRetry,
    findRetrySourceNode,
    resolveMetadataReferences,
} from "./canvas-image-generation-executor";
import { executeAudioGeneration, executeAudioRetry, executeVideoDraftUpgrade, executeVideoGeneration, executeVideoRetry } from "./canvas-media-generation-executors";
import { executeTextGeneration, executeTextRetry } from "./canvas-text-generation-executor";
import {
    applyCanvasAudioTaskUpdate,
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    applyCanvasVideoTaskUpdate,
    applyGenerationTaskResultToNodes,
    shouldReportGenerationTaskPersistError,
    buildGenerationConfig,
    canvasTaskCompleted,
    canvasTaskFailed,
    canvasUsesWorkflowProvider,
    getGenerationCount,
    canvasVideoTaskFromMetadata,
    canvasVideoTaskId,
    workflowAudioTask,
    workflowImageTask,
    workflowVideoTask,
    type CanvasNodeTaskRun,
} from "./canvas-generation-task-sync";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/types/canvas";
import { applyCameraPrompt } from "./utils/canvas-camera";
import { isCanvasImageNodeType, isPanoramaNodeType } from "./utils/canvas-panorama";
import { canvasNodePrompt } from "./utils/canvas-resource-references";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_ERROR = "error" as const;

export type CanvasGenerationHost = {
    projectId: string;
    effectiveConfig: AiConfig;
    message: { error: (content: string) => void; warning: (content: string) => void };
    openConfigDialog: (shouldPromptContinue?: boolean) => void;
    isAiConfigReady: (config: AiConfig, model: string) => boolean;
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    runningRequestRef: { current: symbol | null };
    nodeTaskRunsRef: { current: Map<string, CanvasNodeTaskRun> };
    historyCommitTimerRef: { current: ReturnType<typeof setTimeout> | null };
    pollingVideoNodeIdsRef: { current: Map<string, AbortController> };
    pollingImageNodeIdsRef: { current: Map<string, AbortController> };
    pollingAudioNodeIdsRef: { current: Map<string, AbortController> };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setRunningNodeId: Dispatch<SetStateAction<string | null>>;
    setMaskEditNodeId: Dispatch<SetStateAction<string | null>>;
    setAngleNodeId: Dispatch<SetStateAction<string | null>>;
    submitNodeTask: <T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<T>, generation?: symbol) => Promise<T>;
    isNodeTaskActive: (nodeId: string, id?: string) => boolean;
    handleStopNode: (nodeId: string) => Promise<void>;
    rememberNodeTask: <T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string | undefined, task: T) => T;
};

export type CanvasGenerationRun = {
    nodeId: string;
    mode: CanvasNodeGenerationMode;
    prompt: string;
    draftTaskId?: string;
    retry: boolean;
    sourceNode?: CanvasNodeData;
    generationConfig: AiConfig;
    workflowRun: boolean;
    overwriteExisting: boolean;
    runningRequest: symbol;
    preparingRun?: CanvasNodeTaskRun;
    generationContext: NodeGenerationContext;
    effectivePrompt: string;
    requestPrompt: string;
    markSourceStatus: boolean;
    editingTextNode: boolean;
    generationStartedAt: number;
    textTaskId: string;
    pendingChildIds: string[];
    submittedTask: { current?: { nodeId: string; id: string } };
};

type CanvasGenerationExecutorInput = Omit<CanvasGenerationHost, "effectiveConfig" | "message" | "openConfigDialog" | "isAiConfigReady">;

export function useCanvasGenerationExecutor(input: CanvasGenerationExecutorInput) {
    const { message } = App.useApp();
    const effectiveConfig = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const {
        projectId,
        nodesRef,
        connectionsRef,
        runningRequestRef,
        nodeTaskRunsRef,
        historyCommitTimerRef,
        pollingVideoNodeIdsRef,
        pollingImageNodeIdsRef,
        pollingAudioNodeIdsRef,
        setNodes,
        setConnections,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        setRunningNodeId,
        setMaskEditNodeId,
        setAngleNodeId,
        submitNodeTask,
        isNodeTaskActive,
        handleStopNode,
        rememberNodeTask,
    } = input;

    const hostOf = useCallback((): CanvasGenerationHost => ({
        projectId,
        effectiveConfig,
        message,
        openConfigDialog,
        isAiConfigReady,
        nodesRef,
        connectionsRef,
        runningRequestRef,
        nodeTaskRunsRef,
        historyCommitTimerRef,
        pollingVideoNodeIdsRef,
        pollingImageNodeIdsRef,
        pollingAudioNodeIdsRef,
        setNodes,
        setConnections,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        setRunningNodeId,
        setMaskEditNodeId,
        setAngleNodeId,
        submitNodeTask,
        isNodeTaskActive,
        handleStopNode,
        rememberNodeTask,
    }), [connectionsRef, effectiveConfig, handleStopNode, historyCommitTimerRef, isAiConfigReady, isNodeTaskActive, message, nodeTaskRunsRef, nodesRef, openConfigDialog, pollingAudioNodeIdsRef, pollingImageNodeIdsRef, pollingVideoNodeIdsRef, projectId, rememberNodeTask, runningRequestRef, setAngleNodeId, setConnections, setDialogNodeId, setMaskEditNodeId, setNodes, setRunningNodeId, setSelectedConnectionId, setSelectedNodeIds, submitNodeTask]);

    const executeGeneration = useCallback(async (nodeId: string, mode: CanvasNodeGenerationMode, prompt: string, draftTaskId?: string, retry = false) => {
        const host = hostOf();
        const sourceNode = nodesRef.current.find((node) => node.id === nodeId);
        const specError = missingNodeGenerationSpec(sourceNode);
        if (specError) {
            message.error(specError);
            return;
        }
        const generationConfig = buildGenerationConfig(effectiveConfig, sourceNode, mode);
        if (draftTaskId) Object.assign(generationConfig, { videoMode: "normal", vquality: "1080p" });
        const workflowRun = mode !== "text" && canvasUsesWorkflowProvider(generationConfig);
        if (workflowRun && !useUserStore.getState().token) {
            message.error(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        if (!isAiConfigReady(generationConfig, generationConfig.model)) {
            openConfigDialog(true);
            return;
        }
        const outputCount = mode === "image" ? getGenerationCount(generationConfig.count) : 1;
        const mediaType = mode === "image" ? CanvasNodeType.Image : mode === "video" ? CanvasNodeType.Video : mode === "audio" ? CanvasNodeType.Audio : undefined;
        const reuseInPlace = Boolean(mediaType && canGenerateMediaInPlace(sourceNode, mediaType, outputCount));
        const overwriteExisting = reuseInPlace || (retry && sourceNode?.type === mode && !sourceNode.metadata?.isBatchRoot
            && Boolean(sourceNode.metadata?.content || sourceNode.metadata?.clientTaskId)
            && (mode !== "image" || workflowRun || !imageLayerDecomposition(catalogImageProfile(generationConfig, generationConfig.model, generationConfig.imageChannelId))));
        const runningRequest = Symbol();
        runningRequestRef.current = runningRequest;
        setRunningNodeId(nodeId);
        const preparingRun: CanvasNodeTaskRun | undefined = overwriteExisting ? nodeTaskRunsRef.current.get(nodeId) || { id: "", controller: new AbortController() } : undefined;
        if (preparingRun) {
            preparingRun.preparing = runningRequest;
            nodeTaskRunsRef.current.set(nodeId, preparingRun);
        }
        const sourceTextContent = sourceNode?.type === CanvasNodeType.Text ? sourceNode.metadata?.content?.trim() || "" : "";
        const editingTextNode = mode === "text" && Boolean(sourceTextContent) && !overwriteExisting;
        const generationContext = draftTaskId ? buildNodeGenerationContext(nodeId, [], [], prompt) : await hydrateNodeGenerationContext(
            buildNodeGenerationContext(nodeId, nodesRef.current, connectionsRef.current, editingTextNode ? `请根据要求修改以下文本。\n\n原文：\n${sourceTextContent}\n\n修改要求：\n${prompt}` : prompt),
        );
        const effectivePrompt = generationContext.prompt.trim();
        const requestPrompt = mode === "image" && !isPanoramaNodeType(sourceNode?.type) ? applyCameraPrompt(effectivePrompt, sourceNode?.metadata?.cameraControl) : effectivePrompt;
        const markSourceStatus = !isCanvasImageNodeType(sourceNode?.type) && !editingTextNode;
        const statusPrompt = sourceNode?.type === CanvasNodeType.Config ? effectivePrompt : prompt;
        if (!effectivePrompt && (mode === "text" || (mode === "audio" && !workflowRun))) {
            if (runningRequestRef.current === runningRequest) setRunningNodeId(null);
            return;
        }
        const textTaskId = mode === "text" ? `client_text_task_${nanoid()}` : "";
        const run: CanvasGenerationRun = {
            nodeId, mode, prompt, draftTaskId, retry, sourceNode, generationConfig, workflowRun, overwriteExisting, runningRequest, preparingRun, generationContext, effectivePrompt, requestPrompt, markSourceStatus, editingTextNode,
            generationStartedAt: Date.now(),
            textTaskId,
            pendingChildIds: [],
            submittedTask: {},
        };
        try {
            if (overwriteExisting && (nodeTaskRunsRef.current.get(nodeId) !== preparingRun || preparingRun?.preparing !== runningRequest)) return;
            const currentStatus = nodesRef.current.find((node) => node.id === nodeId)?.metadata?.status;
            if (preparingRun?.id && !preparingRun.controller.signal.aborted
                && (preparingRun.submission || currentStatus === "loading" || currentStatus === "stopping")
                && !canvasTaskCompleted(preparingRun.task?.status) && !canvasTaskFailed(preparingRun.task?.status)) {
                await handleStopNode(nodeId);
                if (nodeTaskRunsRef.current.get(nodeId) !== preparingRun || preparingRun.preparing !== runningRequest
                    || (!preparingRun.controller.signal.aborted && !canvasTaskCompleted(preparingRun.task?.status) && !canvasTaskFailed(preparingRun.task?.status))) return;
            }
            if (overwriteExisting && !nodesRef.current.some((node) => node.id === nodeId && !node.metadata?.isBatchRoot)) return;
            if (mode !== "audio" && preparingRun?.preparing === runningRequest) delete preparingRun.preparing;
            if (markSourceStatus) setNodes((prev) => prev.map((node) => node.id === nodeId ? {
                ...node,
                metadata: {
                    ...node.metadata, prompt: statusPrompt,
                    ...(mode === "text" && sourceNode?.type !== CanvasNodeType.Config ? { clientTaskId: textTaskId, taskBackend: undefined } : {}),
                    ...(overwriteExisting ? { ...mediaVersionFieldsBeforeReplace(sourceNode), content: undefined, storageKey: "" } : {}),
                    status: NODE_STATUS_LOADING, startedAt: run.generationStartedAt,
                    durationMs: undefined, errorDetails: undefined,
                },
            } : node));
            if (mode === "image") {
                await executeImageGeneration(host, run);
                return;
            }
            if (mode === "video" && draftTaskId) {
                await executeVideoDraftUpgrade(host, run);
                return;
            }
            if (mode === "video") {
                await executeVideoGeneration(host, run);
                return;
            }
            if (mode === "audio") {
                await executeAudioGeneration(host, run);
                return;
            }
            await executeTextGeneration(host, run);
        } catch (error) {
            if (run.submittedTask.current && !isNodeTaskActive(run.submittedTask.current.nodeId, run.submittedTask.current.id)) return;
            const errorDetails = error instanceof Error ? error.message : "生成失败";
            message.error(errorDetails);
            setNodes((prev) => {
                const isConfigNode = sourceNode?.type === CanvasNodeType.Config;
                if (mode === "text" && !prev.some((node) => (node.id === nodeId && isConfigNode) || (node.metadata?.clientTaskId === textTaskId && isNodeTaskActive(node.id, textTaskId)))) return prev;
                return prev.map((node) => {
                    if (mode === "text" && (node.id !== nodeId || !isConfigNode) && (node.metadata?.clientTaskId !== textTaskId || !isNodeTaskActive(node.id, textTaskId))) return node;
                    if (node.id !== nodeId && !run.pendingChildIds.includes(node.id)) return node;
                    if (node.id === nodeId && !markSourceStatus) return node;
                    return { ...node, metadata: { ...node.metadata, status: NODE_STATUS_ERROR, errorDetails } };
                });
            });
        } finally {
            if (runningRequestRef.current === runningRequest) setRunningNodeId(null);
        }
    }, [connectionsRef, effectiveConfig, handleStopNode, hostOf, isAiConfigReady, isNodeTaskActive, message, nodeTaskRunsRef, nodesRef, openConfigDialog, runningRequestRef, setNodes, setRunningNodeId]);

    const executeRetry = useCallback(async (node: CanvasNodeData) => {
        if (node.type === CanvasNodeType.Video && !node.metadata?.videoDraft && node.metadata?.videoDraftTaskId) return executeGeneration(node.id, "video", node.metadata.composerContent || "", node.metadata.videoDraftTaskId, true);
        const existingTaskId = (node.metadata?.taskId || node.metadata?.imageTaskId || node.metadata?.videoTaskId || node.metadata?.audioTaskId || "").trim();
        if (existingTaskId && !existingTaskId.startsWith("client_")) {
            try {
                const current = await getGenerationTask(existingTaskId);
                if (current.task.canRecoverMedia) {
                    setNodes((prev) => prev.map((item) => (item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, errorDetails: undefined, progress: 0 } } : item)));
                    await recoverGenerationTaskMedia(existingTaskId);
                    return;
                }
            } catch {
                // 任务不可恢复时继续走重新生成。
            }
        }
        const host = hostOf();
        const sourceNode = findRetrySourceNode(node.id, nodesRef.current, connectionsRef.current) || node;
        const isPanorama = isPanoramaNodeType(node.type);
        const retryMode: CanvasNodeGenerationMode = node.type === CanvasNodeType.Text ? "text" : node.type === CanvasNodeType.Video ? "video" : node.type === CanvasNodeType.Audio ? "audio" : "image";
        const specNode = isPanorama ? node : sourceNode;
        const specError = missingNodeGenerationSpec(specNode);
        if (specError) {
            message.error(specError);
            return;
        }
        const batchRoot = node.metadata?.batchRootId ? nodesRef.current.find((item) => item.id === node.metadata?.batchRootId) : null;
        const savedImageMetadata = isCanvasImageNodeType(node.type) ? { ...batchRoot?.metadata, ...node.metadata } : undefined;
        const useCurrentImageInputs = node.type === CanvasNodeType.Image && node.metadata?.retryWithCurrentImageInputs === true;
        const generationType = useCurrentImageInputs ? undefined : savedImageMetadata?.generationType;
        const useSavedImageMetadata = Boolean(generationType);
        const generationConfig = { ...buildGenerationConfig(effectiveConfig, specNode, retryMode), count: "1" };
        const retryWorkflow = node.type !== CanvasNodeType.Text && canvasUsesWorkflowProvider(generationConfig);
        const batchPrimaryId = retryWorkflow && isCanvasImageNodeType(node.type) && node.metadata?.isBatchRoot ? node.metadata.primaryImageId : undefined;
        const retryTargetId = batchPrimaryId && nodesRef.current.some((item) => item.id === batchPrimaryId) ? batchPrimaryId : node.id;
        const retryBatchRootId = isCanvasImageNodeType(node.type) ? (retryTargetId === node.id ? node.metadata?.batchRootId : node.id) : undefined;
        const retryBatchRoot = retryBatchRootId ? nodesRef.current.find((item) => item.id === retryBatchRootId) : null;
        const retryMirrorsRoot = retryBatchRoot?.metadata?.primaryImageId === retryTargetId;
        if (retryWorkflow && !useUserStore.getState().token) {
            message.error(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        if (!isAiConfigReady(generationConfig, generationConfig.model)) {
            openConfigDialog(true);
            return;
        }
        const context = useSavedImageMetadata ? null : await hydrateNodeGenerationContext(
            buildNodeGenerationContext(sourceNode.id, nodesRef.current, connectionsRef.current, canvasNodePrompt(sourceNode) || canvasNodePrompt(node)),
        ).catch((error: unknown) => {
            if (!useCurrentImageInputs) throw error;
            return null;
        });
        const prompt = (isPanorama ? savedImageMetadata?.panoramaFinalPrompt || "" : savedImageMetadata?.prompt || (useCurrentImageInputs ? "" : context?.prompt) || "").trim();
        const requestPrompt = isPanorama || !isCanvasImageNodeType(node.type) ? prompt : applyCameraPrompt(prompt, savedImageMetadata?.cameraControl || node.metadata?.cameraControl);
        if (!prompt && !retryWorkflow) {
            message.warning("找不到提示词，无法重试");
            return;
        }
        const useReferenceImages = generationType ? generationType === "edit" : Boolean(context?.referenceImages.length);
        const retryReferenceImages = useSavedImageMetadata && savedImageMetadata ? await resolveMetadataReferences(savedImageMetadata) : useReferenceImages ? (context?.referenceImages || []) : [];
        if ((useCurrentImageInputs && !context) || (useReferenceImages && !retryReferenceImages)) {
            message.error("参考图片已丢失，无法继续重试");
            setNodes((prev) => prev.map((item) => (item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails: "参考图片已丢失，无法继续重试" } } : item)));
            return;
        }
        const retryImages = retryReferenceImages || [];
        const runningRequest = Symbol();
        runningRequestRef.current = runningRequest;
        setRunningNodeId(node.id);
        const retryStartedAt = Date.now();
        const retrySuffix = nanoid();
        const retryVideoTaskId = node.type === CanvasNodeType.Video ? `client_video_task_${retrySuffix}` : "";
        const retryImageTaskId = isCanvasImageNodeType(node.type) ? `client_image_task_${retrySuffix}` : "";
        const retryAudioTaskId = node.type === CanvasNodeType.Audio ? `client_audio_task_${retrySuffix}` : "";
        const retryClientTaskId = retryVideoTaskId || retryImageTaskId || retryAudioTaskId || (node.type === CanvasNodeType.Text ? `client_text_task_${retrySuffix}` : "");
        setNodes((prev) => prev.map((item) => {
            const isRetryTarget = item.id === retryTargetId;
            if (!isRetryTarget && !(retryMirrorsRoot && item.id === retryBatchRootId)) return item;
            const metadata: CanvasNodeMetadata = {
                ...item.metadata,
                clientTaskId: isRetryTarget ? retryClientTaskId || undefined : undefined,
                taskBackend: retryWorkflow ? "workflow" : undefined,
                status: NODE_STATUS_LOADING,
                errorDetails: undefined,
                content: undefined,
                storageKey: "",
                progress: 0,
                startedAt: retryStartedAt,
                ...(item.type === CanvasNodeType.Video ? { mode: generationConfig.videoMode, videoDraft: generationConfig.videoMode === "draft", videoDraftTaskId: undefined, videoTaskId: retryVideoTaskId, videoTaskTranslation: undefined } : {}),
                ...(isCanvasImageNodeType(item.type) ? { imageTaskId: isRetryTarget || retryMirrorsRoot && !retryWorkflow ? retryImageTaskId : undefined, imageTaskResultId: undefined } : {}),
                ...(item.type === CanvasNodeType.Audio ? { audioTaskId: retryAudioTaskId, audioTaskResultId: undefined } : {}),
            };
            return { ...item, metadata };
        }));
        try {
            if (node.type === CanvasNodeType.Text) {
                if (!context) return;
                await executeTextRetry(host, { node, retryClientTaskId, generationConfig, context, prompt });
                return;
            }
            if (node.type === CanvasNodeType.Video) {
                await executeVideoRetry(host, { node, retryVideoTaskId, retryStartedAt, generationConfig, retryWorkflow, requestPrompt, context, retryImages });
                return;
            }
            if (node.type === CanvasNodeType.Audio) {
                await executeAudioRetry(host, { node, sourceNode, retryAudioTaskId, retryStartedAt, generationConfig, retryWorkflow, prompt, context });
                return;
            }
            await executeImageRetry(host, {
                node, retryTargetId, retryBatchRootId, retryMirrorsRoot, retryImageTaskId, retryStartedAt, generationConfig, retryWorkflow, requestPrompt, prompt, isPanorama, useReferenceImages, retryImages, generationType, savedImageMetadata, useCurrentImageInputs,
            });
        } catch (error) {
            if (retryClientTaskId && !isNodeTaskActive(retryTargetId, retryClientTaskId)) return;
            const errorDetails = error instanceof Error ? error.message : "生成失败";
            message.error(errorDetails);
            if (retryWorkflow && isCanvasImageNodeType(node.type)) {
                const failedTask: CanvasImageTask = { id: retryImageTaskId, source: "workflow", status: "failed", error: { message: errorDetails } };
                setNodes((prev) => applyCanvasImageTaskUpdate(prev, retryTargetId, failedTask, retryStartedAt, { width: node.width, height: node.height }, retryImageTaskId));
                setConnections((prev) => isNodeTaskActive(retryTargetId, retryImageTaskId) ? applyCanvasImageTaskConnections(prev, retryTargetId, failedTask, retryBatchRootId) : prev);
            } else {
                setNodes((prev) => node.type !== CanvasNodeType.Text || (isNodeTaskActive(node.id, retryClientTaskId) && prev.some((item) => item.id === node.id && item.metadata?.clientTaskId === retryClientTaskId)) ? prev.map((item) => (item.id === retryTargetId || (retryMirrorsRoot && item.id === retryBatchRootId) ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item)) : prev);
            }
        } finally {
            if (runningRequestRef.current === runningRequest) setRunningNodeId(null);
        }
    }, [connectionsRef, effectiveConfig, executeGeneration, hostOf, isAiConfigReady, isNodeTaskActive, message, nodesRef, openConfigDialog, runningRequestRef, setConnections, setNodes, setRunningNodeId]);

    const executeImageMaskEdit = useCallback((node: CanvasNodeData, payload: CanvasImageMaskEditPayload) => runImageMaskEdit(hostOf(), node, payload), [hostOf]);
    const executeImageAngle = useCallback((node: CanvasNodeData, params: CanvasImageAngleParams) => runImageAngle(hostOf(), node, params), [hostOf]);

    const shouldDeferCanvasTaskPoll = useCallback((nodeId: string) => {
        const run = nodeTaskRunsRef.current.get(nodeId);
        return Boolean(run?.submission || run?.preparing);
    }, [nodeTaskRunsRef]);

    const syncRunningCanvasTasks = useCallback(() => {
        nodesRef.current.filter((node) => node.metadata?.status === "stopping" && !node.metadata.errorDetails).forEach((node) => { void handleStopNode(node.id); });
        nodesRef.current.filter((node) => node.type === CanvasNodeType.Video && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && canvasVideoTaskId(node.metadata)).forEach((node) => {
            if (shouldDeferCanvasTaskPoll(node.id)) return;
            if (pollingVideoNodeIdsRef.current.has(node.id)) return;
            const taskId = canvasVideoTaskId(node.metadata);
            const workflowTask = node.metadata?.taskBackend === "workflow" || isWorkflowTaskId(taskId);
            const workflowToken = workflowTask ? useUserStore.getState().token : "";
            const generationConfig = buildGenerationConfig(effectiveConfig, node, "video");
            const generation = generationFromConfig(generationConfig, Date.now() - (node.metadata?.startedAt || Date.now()));
            if (!taskId || (!workflowTask && !isAiConfigReady(generationConfig, generationConfig.model))) return;
            const controller = new AbortController();
            pollingVideoNodeIdsRef.current.set(node.id, controller);
            void (workflowTask
                ? getWorkflowTask(workflowToken, taskId, controller.signal).then((task) => workflowVideoTask(task, workflowToken))
                : pollVideoGenerationTaskStatus(generationConfig, canvasVideoTaskFromMetadata(node.metadata), controller.signal))
                .then(async (result) => {
                    if (controller.signal.aborted) return;
                    const task = rememberNodeTask(node.id, node.metadata?.clientTaskId, result);
                    if (!isNodeTaskActive(node.id, node.metadata?.clientTaskId)) return;
                    await applyGenerationTaskResultToNodes({
                        nodeId: node.id,
                        canvasId: projectId,
                        task,
                        kind: "video",
                        generation,
                        signal: controller.signal,
                        nodesRef,
                        setNodes,
                        connectionsRef,
                        setConnections,
                        onError: (error) => {
                            if (!shouldReportGenerationTaskPersistError(error)) return;
                            const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                            setNodes((prev) => prev.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item));
                        },
                        commitNodes: (nodes, ready) => applyCanvasVideoTaskUpdate(nodes, node.id, ready, generationConfig, node.metadata?.startedAt || Date.now(), { width: node.width, height: node.height }, node.metadata?.clientTaskId),
                    });
                })
                .catch(() => undefined)
                .finally(() => { pollingVideoNodeIdsRef.current.delete(node.id); });
        });
        nodesRef.current.filter((node) => isCanvasImageNodeType(node.type) && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && node.metadata.imageTaskId).forEach((node) => {
            if (shouldDeferCanvasTaskPoll(node.id)) return;
            if (pollingImageNodeIdsRef.current.has(node.id) || !node.metadata?.imageTaskId) return;
            const imageTaskId = node.metadata.imageTaskId;
            const workflowTask = node.metadata.taskBackend === "workflow" || isWorkflowTaskId(imageTaskId);
            const workflowToken = workflowTask ? useUserStore.getState().token : "";
            const generationConfig = buildGenerationConfig(effectiveConfig, node, "image");
            const generation = generationFromConfig(generationConfig, Date.now() - (node.metadata?.startedAt || Date.now()));
            const controller = new AbortController();
            pollingImageNodeIdsRef.current.set(node.id, controller);
            void (workflowTask
                ? getWorkflowTask(workflowToken, imageTaskId, controller.signal).then((task) => workflowImageTask(task, workflowToken, generation))
                : pollCanvasImageTaskStatus(imageTaskId, controller.signal, generation))
                .then(async (result) => {
                    if (controller.signal.aborted) return;
                    const task = rememberNodeTask(node.metadata?.clientTaskId ? node.id : node.metadata?.primaryImageId || node.id, node.metadata?.clientTaskId || imageTaskId, result);
                    if (!node.metadata?.isBatchRoot && !isNodeTaskActive(node.id, node.metadata?.clientTaskId)) return;
                    await applyGenerationTaskResultToNodes({
                        nodeId: node.id,
                        canvasId: projectId,
                        task,
                        kind: "image",
                        generation,
                        signal: controller.signal,
                        nodesRef,
                        setNodes,
                        connectionsRef,
                        setConnections,
                        onError: (error) => {
                            if (!shouldReportGenerationTaskPersistError(error)) return;
                            const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                            setNodes((prev) => prev.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item));
                        },
                        commitNodes: (nodes, ready) => applyCanvasImageTaskUpdate(nodes, node.id, ready, node.metadata?.startedAt || Date.now(), { width: node.width, height: node.height }, node.metadata?.clientTaskId),
                        commitConnections: (connections, ready) => node.metadata?.isBatchRoot || isNodeTaskActive(node.id, node.metadata?.clientTaskId) ? applyCanvasImageTaskConnections(connections, node.id, ready, node.metadata?.batchRootId) : connections,
                    });
                })
                .catch((error) => {
                    if (controller.signal.aborted || (error instanceof DOMException && error.name === "AbortError")) return;
                    if (!shouldReportGenerationTaskPersistError(error)) return;
                    const errorDetails = error instanceof Error ? error.message : "";
                    if (!errorDetails.includes("生成") && !errorDetails.includes("素材") && !errorDetails.includes("存储")) return;
                    setNodes((prev) => prev.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item));
                })
                .finally(() => { pollingImageNodeIdsRef.current.delete(node.id); });
        });
        nodesRef.current.filter((node) => node.type === CanvasNodeType.Audio && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && node.metadata.audioTaskId).forEach((node) => {
            if (shouldDeferCanvasTaskPoll(node.id)) return;
            if (pollingAudioNodeIdsRef.current.has(node.id) || !node.metadata?.audioTaskId) return;
            const audioTaskId = node.metadata.audioTaskId;
            const workflowTask = node.metadata.taskBackend === "workflow" || isWorkflowTaskId(audioTaskId);
            const workflowToken = workflowTask ? useUserStore.getState().token : "";
            const generationConfig = buildGenerationConfig(effectiveConfig, node, "audio");
            const generation = generationFromConfig(generationConfig, Date.now() - (node.metadata?.startedAt || Date.now()));
            const controller = new AbortController();
            pollingAudioNodeIdsRef.current.set(node.id, controller);
            void (workflowTask
                ? getWorkflowTask(workflowToken, audioTaskId, controller.signal).then((task) => workflowAudioTask(task, workflowToken))
                : pollCanvasAudioTaskStatus(audioTaskId, controller.signal))
                .then(async (task) => {
                    if (controller.signal.aborted) return;
                    rememberNodeTask(node.id, node.metadata?.clientTaskId, task);
                    if (!isNodeTaskActive(node.id, node.metadata?.clientTaskId)) return;
                    await applyGenerationTaskResultToNodes({
                        nodeId: node.id,
                        canvasId: projectId,
                        task,
                        kind: "audio",
                        generation,
                        signal: controller.signal,
                        nodesRef,
                        setNodes,
                        connectionsRef,
                        setConnections,
                        onError: (error) => {
                            if (!shouldReportGenerationTaskPersistError(error)) return;
                            const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                            setNodes((prev) => prev.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item));
                        },
                        commitNodes: (nodes, ready) => applyCanvasAudioTaskUpdate(nodes, node.id, ready, node.metadata?.startedAt || Date.now(), node.metadata?.clientTaskId),
                    });
                })
                .catch(() => undefined)
                .finally(() => { pollingAudioNodeIdsRef.current.delete(node.id); });
        });
    }, [effectiveConfig, handleStopNode, isAiConfigReady, isNodeTaskActive, nodeTaskRunsRef, nodesRef, pollingAudioNodeIdsRef, pollingImageNodeIdsRef, pollingVideoNodeIdsRef, rememberNodeTask, setConnections, setNodes, shouldDeferCanvasTaskPoll]);

    return { executeGeneration, executeRetry, executeImageMaskEdit, executeImageAngle, syncRunningCanvasTasks };
}
