"use client";

import { useCallback, type Dispatch, type SetStateAction } from "react";
import { App } from "antd";
import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { imageLayerDecomposition } from "@/shared/lib/catalog-capability";
import { canGenerateMediaInPlace } from "@/features/canvas/lib/canvas-generation-layout";
import { mediaVersionFieldsBeforeReplace } from "@/features/canvas/lib/canvas-media-versions";
import { missingNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { getGenerationTask, recoverGenerationTaskMedia } from "@/shared/api/generation-task/generation-task";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { type AiConfig } from "@/shared/lib/model-config-pure";
import { useUserStore } from "@/shared/stores/use-user-store";
import { generationTaskCompletedStatus, generationTaskFailedStatus, type GenerationRuntimeRegistry } from "@/shared/generation-runtime";
import { useCanvasRunningTaskSync } from "./use-canvas-running-task-sync";

import type { CanvasAudioTask } from "@/shared/api/audio";
import type { CanvasImageTask } from "@/shared/api/image";
import type { VideoResponse } from "@/shared/api/video";
import { buildNodeGenerationContext, hydrateNodeGenerationContext, type NodeGenerationContext } from "./components/canvas-node-generation";
import type { CanvasImageAngleParams } from "./components/canvas-node-angle-dialog";
import type { CanvasImageMaskEditPayload } from "@/features/canvas/components/canvas-node-mask-edit-dialog";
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
import { applyCanvasImageTaskConnections, applyCanvasImageTaskUpdate, buildGenerationConfig, canvasUsesWorkflowProvider, getGenerationCount, type CanvasNodeTaskRun } from "./canvas-generation-task-sync";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { applyCameraPrompt } from "./utils/canvas-camera";
import { isCanvasImageNodeType, isPanoramaNodeType } from "./utils/canvas-panorama";
import { canvasNodePrompt } from "./utils/canvas-resource-references";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_ERROR = "error" as const;

export type CanvasGenerationHost = {
    projectId: string;
    /** 与轮询/节点任务共享的唯一生成运行时（状态机/版本/ACK/取消）。 */
    generationRuntime: GenerationRuntimeRegistry;
    effectiveConfig: AiConfig;
    message: { error: (content: string) => void; warning: (content: string) => void };
    openConfigDialog: (shouldPromptContinue?: boolean) => void;
    isAiConfigReady: (config: AiConfig, model: string) => boolean;
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    runningRequestRef: { current: number | null };
    nodeTaskRunsRef: { current: Map<string, CanvasNodeTaskRun> };
    historyCommitTimerRef: { current: ReturnType<typeof setTimeout> | null };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setRunningNodeId: Dispatch<SetStateAction<string | null>>;
    setMaskEditNodeId: Dispatch<SetStateAction<string | null>>;
    setAngleNodeId: Dispatch<SetStateAction<string | null>>;
    submitNodeTask: <T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<T>, generation?: number) => Promise<T>;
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
    runningRequest: number;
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
        generationRuntime,
        nodesRef,
        connectionsRef,
        runningRequestRef,
        nodeTaskRunsRef,
        historyCommitTimerRef,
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
        generationRuntime,
        effectiveConfig,
        message,
        openConfigDialog,
        isAiConfigReady,
        nodesRef,
        connectionsRef,
        runningRequestRef,
        nodeTaskRunsRef,
        historyCommitTimerRef,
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
    }), [connectionsRef, effectiveConfig, generationRuntime, handleStopNode, historyCommitTimerRef, isAiConfigReady, isNodeTaskActive, message, nodeTaskRunsRef, nodesRef, openConfigDialog, projectId, rememberNodeTask, runningRequestRef, setAngleNodeId, setConnections, setDialogNodeId, setMaskEditNodeId, setNodes, setRunningNodeId, setSelectedConnectionId, setSelectedNodeIds, submitNodeTask]);

    const executeGeneration = useCallback(async (nodeId: string, mode: CanvasNodeGenerationMode, prompt: string, draftTaskId?: string, retry = false) => {
        const host = hostOf();
        const sourceNode = nodesRef.current.find((node) => node.id === nodeId);
        const specError = missingNodeGenerationSpec(sourceNode);
        if (specError) {
            message.error(specError);
            return;
        }
        const generationConfig = buildGenerationConfig(effectiveConfig, sourceNode, mode);
        const workflowRun = mode !== "text" && canvasUsesWorkflowProvider(generationConfig);
        if (workflowRun && !(useUserStore.getState().user?.id ?? "")) {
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
        // 准备/运行请求版本统一由 shared/generation-runtime 登记（不再使用独立 Symbol 版本）。
        const runningRequest = generationRuntime.begin(`${projectId}:${nodeId}`).version;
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
                && !generationTaskCompletedStatus(preparingRun.task?.status) && !generationTaskFailedStatus(preparingRun.task?.status)) {
                await handleStopNode(nodeId);
                if (nodeTaskRunsRef.current.get(nodeId) !== preparingRun || preparingRun.preparing !== runningRequest
                    || (!preparingRun.controller.signal.aborted && !generationTaskCompletedStatus(preparingRun.task?.status) && !generationTaskFailedStatus(preparingRun.task?.status))) return;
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
    }, [connectionsRef, effectiveConfig, generationRuntime, handleStopNode, hostOf, isAiConfigReady, isNodeTaskActive, message, nodeTaskRunsRef, nodesRef, openConfigDialog, projectId, runningRequestRef, setNodes, setRunningNodeId]);

    const executeRetry = useCallback(async (node: CanvasNodeData) => {
        if (node.type === CanvasNodeType.Video && !node.metadata?.videoDraft && node.metadata?.videoDraftSourceTaskId) return executeGeneration(node.id, "video", node.metadata.composerContent || "", node.metadata.videoDraftSourceTaskId, true);
        const existingTaskId = (node.metadata?.taskId || "").trim();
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
        if (retryWorkflow && !(useUserStore.getState().user?.id ?? "")) {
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
        const runningRequest = generationRuntime.begin(`${projectId}:${node.id}`).version;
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
                taskId: isRetryTarget || (retryMirrorsRoot && !retryWorkflow) ? retryClientTaskId || undefined : undefined,
                ...(item.type === CanvasNodeType.Video ? { mode: generationConfig.videoMode, videoDraft: generationConfig.videoMode === "draft", videoDraftSourceTaskId: undefined } : {}),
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
    }, [connectionsRef, effectiveConfig, executeGeneration, generationRuntime, hostOf, isAiConfigReady, isNodeTaskActive, message, nodesRef, openConfigDialog, projectId, runningRequestRef, setConnections, setNodes, setRunningNodeId]);

    const executeImageMaskEdit = useCallback((node: CanvasNodeData, payload: CanvasImageMaskEditPayload) => runImageMaskEdit(hostOf(), node, payload), [hostOf]);
    const executeImageAngle = useCallback((node: CanvasNodeData, params: CanvasImageAngleParams) => runImageAngle(hostOf(), node, params), [hostOf]);

    const syncRunningCanvasTasks = useCanvasRunningTaskSync({
        projectId,
        generationRuntime,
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
    });

    return { executeGeneration, executeRetry, executeImageMaskEdit, executeImageAngle, syncRunningCanvasTasks };
}
