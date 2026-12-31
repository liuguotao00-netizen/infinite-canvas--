import { useCallback } from "react";
import { App } from "antd";
import { nanoid } from "nanoid";

import { retryGeneration, type GenerationRunReceipt, type GenerationSubmitReceipt } from "../generation/application/retry";
import { generationFailure, generationPrompt, generationRunAdmission, type GenerationRunIntent } from "../generation/domain/batch";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import {
    catalogVideoCapability,
    videoDraftCapabilityFor,
    videoDraftSupportsReferenceOnly,
    videoSupportsDraftFinalize,
} from "@/shared/lib/catalog-capability";
import { canGenerateMediaInPlace } from "@/features/canvas/lib/canvas-generation-layout";
import { mediaVersionFieldsBeforeReplace, restoreMediaFromCurrentVersion, restoreReplacedMedia, snapshotReplacedMedia, type CanvasReplacedMediaSnapshot } from "@/features/canvas/lib/canvas-media-versions";
import { metadataFromConfig, missingNodeGenerationSpec, readNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { videoProcessingRetryMetadata } from "../media/domain/video-processing";
import { getGenerationTask, recoverGenerationTaskMedia } from "@/shared/api/generation-task/generation-task";
import type { CanvasImageTask } from "@/shared/api/image";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { generationTaskCompletedStatus, generationTaskFailedStatus } from "@/shared/lib/generation-task-status";
import { useCanvasRunningTaskSync } from "./use-canvas-running-task-sync";

import { buildNodeGenerationContext, hydrateNodeGenerationContext, resolveGenerationSpecExtrasForTarget } from "./canvas-generation-context";
import type { ColorGradeBakePort } from "../generation/domain/node-input-expansion";
import type { CanvasImageLightingOptions } from "@/features/canvas/lib/canvas-image-lighting";
import type { PortraitEmotionPayload } from "../media/domain/portrait-emotion";
import { buildPortraitTexturePrompt } from "../media/domain/portrait-texture";
import type { CanvasImageAngleParams } from "./components/canvas-node-angle-dialog";
import type { CanvasGenerationMode as CanvasNodeGenerationMode } from "@/shared/types/canvas";
import { getGenerationResourceNodes } from "./utils/canvas-resource-references";
import {
    executeImageAngle as runImageAngle,
    executeImageEmotion as runImageEmotion,
    executeImageGeneration,
    executeImageLighting as runImageLighting,
    executeImageRetry,
    findRetrySourceNode,
    resolveMetadataReferences,
    type CompositeEmotionPort,
} from "./canvas-image-generation-executor";
import { executeAudioGeneration, executeAudioRetry, executeVideoDraftUpgradeInPlace, executeVideoGeneration, executeVideoRetry } from "./canvas-media-generation-executors";
import { executeTextGeneration, executeTextRetry } from "./canvas-text-generation-executor";
import {
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    buildGenerationConfig,
    canvasUsesWorkflowProvider,
    getGenerationCount,
    restoreVideoDraftAfterUpgradeFailure,
    type CanvasNodeTaskRun,
    type VideoDraftPreviousMediaSnapshot,
} from "./canvas-generation-task-sync";
import { setCanvasNodeTaskProgress } from "./[id]/hooks/use-canvas-generation-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./canvas-generation-executor-types";
import { applyCameraPrompt } from "./utils/canvas-camera";
import { buildPanoramaPrompt, isCanvasImageNodeType, isPanoramaNodeType } from "./utils/canvas-panorama";
import { canvasNodePrompt } from "./utils/canvas-resource-references";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_ERROR = "error" as const;

type CanvasGenerationExecutorInput = Omit<CanvasGenerationHost, "effectiveConfig" | "message" | "openConfigDialog" | "isAiConfigReady"> & {
    compositeEmotion?: CompositeEmotionPort;
    bakeColorGrade?: ColorGradeBakePort;
};

/** 统一拼装非全景图像节点的质感与镜头控制提示词修饰链（生成与重试单源复用）。 */
function decorateImageGenerationPrompt(
    effectivePrompt: string,
    node: CanvasNodeData | undefined,
    cameraControl?: CanvasNodeMetadata["cameraControl"],
): string {
    const basePrompt =
        node?.metadata?.workflowKind === "portrait-texture"
            ? buildPortraitTexturePrompt(effectivePrompt, node.metadata.portraitTexture)
            : effectivePrompt;
    return applyCameraPrompt(basePrompt, cameraControl ?? node?.metadata?.cameraControl);
}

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
        setAngleNodeId,
        setLightingNodeId,
        setEmotionNodeId,
        submitNodeTask,
        isNodeTaskActive,
        handleStopNode,
        rememberNodeTask,
        compositeEmotion,
        bakeColorGrade,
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
        setAngleNodeId,
        setLightingNodeId,
        setEmotionNodeId,
        submitNodeTask,
        isNodeTaskActive,
        handleStopNode,
        rememberNodeTask,
    }), [connectionsRef, effectiveConfig, generationRuntime, handleStopNode, historyCommitTimerRef, isAiConfigReady, isNodeTaskActive, message, nodeTaskRunsRef, nodesRef, openConfigDialog, projectId, rememberNodeTask, runningRequestRef, setAngleNodeId, setConnections, setDialogNodeId, setEmotionNodeId, setLightingNodeId, setNodes, setRunningNodeId, setSelectedConnectionId, setSelectedNodeIds, submitNodeTask]);

    const upgradeVideoDraftInPlace = useCallback(async (node: CanvasNodeData, finalizeResolution: string): Promise<void> => {
        const host = hostOf();
        const sourceNode = nodesRef.current.find((item) => item.id === node.id) ?? node;
        if (sourceNode.type !== CanvasNodeType.Video || sourceNode.metadata?.locked) return;
        if (sourceNode.metadata?.videoDraftStage === "final_generating" && sourceNode.metadata?.status === NODE_STATUS_LOADING) return;
        const sourceDraftTaskId = (
            node.metadata?.videoDraftSourceTaskId ||
            sourceNode.metadata?.videoDraftSourceTaskId ||
            sourceNode.metadata?.taskId ||
            ""
        ).trim();
        if (!sourceDraftTaskId) {
            message.error("缺少原样片任务 ID，无法升级成片");
            return;
        }
        const generationConfig = buildGenerationConfig(effectiveConfig, sourceNode, "video");
        if (!isAiConfigReady(generationConfig, generationConfig.model)) {
            openConfigDialog(true);
            return;
        }
        const draftCapability = videoDraftCapabilityFor(
            generationConfig,
            generationConfig.model,
            generationConfig.videoChannelId || generationConfig.activeChannelId,
        );
        const requestedResolution = finalizeResolution.trim();
        const targetResolution = requestedResolution || draftCapability.finalResolutions[0] || "";
        if (
            !draftCapability.supported ||
            !targetResolution ||
            (draftCapability.finalResolutions.length > 0 && !draftCapability.finalResolutions.includes(targetResolution))
        ) {
            message.error("当前渠道未开放所选样片成片分辨率");
            return;
        }
        const upgradeConfig = {
            ...generationConfig,
            vquality: targetResolution,
            videoMode: "",
        };
        const baseSnapshot = snapshotReplacedMedia(sourceNode);
        const previousMedia: VideoDraftPreviousMediaSnapshot = {
            ...(baseSnapshot || {}),
            ...(sourceNode.metadata?.previewContent
                ? { previewContent: sourceNode.metadata.previewContent, videoPreview: sourceNode.metadata.previewContent }
                : {}),
            taskId: sourceDraftTaskId,
            videoDraftSourceTaskId: sourceDraftTaskId,
        };
        const runningRequest = generationRuntime.begin(`${projectId}:${sourceNode.id}`).version;
        runningRequestRef.current = runningRequest;
        setRunningNodeId(sourceNode.id);
        const startedAt = Date.now();
        const clientTaskId = `client_video_task_${nanoid()}`;
        const existingRun = nodeTaskRunsRef.current.get(sourceNode.id);
        const preparingRun: CanvasNodeTaskRun = {
            id: existingRun?.id || "",
            controller: existingRun?.controller ?? new AbortController(),
            preparing: runningRequest,
            previousMedia,
        };
        nodeTaskRunsRef.current.set(sourceNode.id, preparingRun);
        try {
            const currentStatus = nodesRef.current.find((item) => item.id === sourceNode.id)?.metadata?.status;
            if (
                preparingRun.id &&
                !preparingRun.controller.signal.aborted &&
                (preparingRun.submission || currentStatus === NODE_STATUS_LOADING || currentStatus === "stopping") &&
                !generationTaskCompletedStatus(preparingRun.task?.status) &&
                !generationTaskFailedStatus(preparingRun.task?.status)
            ) {
                await handleStopNode(sourceNode.id);
                if (
                    nodeTaskRunsRef.current.get(sourceNode.id) !== preparingRun ||
                    preparingRun.preparing !== runningRequest ||
                    (!preparingRun.controller.signal.aborted &&
                        !generationTaskCompletedStatus(preparingRun.task?.status) &&
                        !generationTaskFailedStatus(preparingRun.task?.status))
                ) {
                    return;
                }
            }
            if (!nodesRef.current.some((item) => item.id === sourceNode.id)) return;
            if (preparingRun.preparing === runningRequest) delete preparingRun.preparing;
            setCanvasNodeTaskProgress(projectId, sourceNode.id, 0);
            setNodes((prev) =>
                prev.map((item) =>
                    item.id === sourceNode.id
                        ? {
                              ...item,
                              metadata: {
                                  ...item.metadata,
                                  ...mediaVersionFieldsBeforeReplace(sourceNode),
                                  status: NODE_STATUS_LOADING,
                                  startedAt,
                                  clientTaskId,
                                  taskId: clientTaskId,
                                  taskBackend: undefined,
                                  content: undefined,
                                  storageKey: "",
                                  assetId: undefined,
                                  durationMs: undefined,
                                  errorDetails: undefined,
                                  generationFailure: undefined,
                                  deliveryReceipt: undefined,
                                  generationEffectKeys: undefined,
                                  inputSnapshot: undefined,
                                  vquality: targetResolution,
                                  mode: undefined,
                                  videoDraft: false,
                                  videoDraftStage: "final_generating",
                                  videoDraftSourceTaskId: sourceDraftTaskId,
                                  videoDraftResolution: targetResolution,
                                  videoDraftError: undefined,
                              },
                          }
                        : item,
                ),
            );
            await executeVideoDraftUpgradeInPlace(host, {
                node: sourceNode,
                clientTaskId,
                startedAt,
                upgradeConfig,
                sourceDraftTaskId,
                finalizeResolution: targetResolution,
                runningRequest,
                previousMedia,
            });
        } catch (error) {
            const stopped =
                !isNodeTaskActive(sourceNode.id, clientTaskId) ||
                (error instanceof DOMException && error.name === "AbortError");
            const errorDetails = stopped
                ? "已停止生成成片"
                : error instanceof Error && error.message
                  ? error.message
                  : "生成成片失败";
            if (!stopped) message.error(errorDetails);
            setCanvasNodeTaskProgress(projectId, sourceNode.id, null);
            setNodes((prev) =>
                prev.map((item) =>
                    item.id === sourceNode.id && item.metadata?.videoDraftStage === "final_generating"
                        ? {
                              ...item,
                              metadata: restoreVideoDraftAfterUpgradeFailure(item.metadata, errorDetails, previousMedia),
                          }
                        : item,
                ),
            );
        } finally {
            setNodes((prev) =>
                prev.map((item) => {
                    if (item.id !== sourceNode.id) return item;
                    if (item.metadata?.status === "stopped" && item.metadata.videoDraftStage === "final_generating") {
                        setCanvasNodeTaskProgress(projectId, sourceNode.id, null);
                        return {
                            ...item,
                            metadata: restoreVideoDraftAfterUpgradeFailure(item.metadata, "已停止生成成片", previousMedia),
                        };
                    }
                    return item;
                }),
            );
            if (runningRequestRef.current === runningRequest) setRunningNodeId(null);
        }
    }, [effectiveConfig, generationRuntime, handleStopNode, hostOf, isAiConfigReady, isNodeTaskActive, message, nodeTaskRunsRef, nodesRef, openConfigDialog, projectId, runningRequestRef, setNodes, setRunningNodeId]);

    const executeGeneration = useCallback(async (nodeId: string, mode: CanvasNodeGenerationMode, prompt: string) => {
        const host = hostOf();
        const sourceNode = nodesRef.current.find((node) => node.id === nodeId);
        const specError = missingNodeGenerationSpec(sourceNode);
        if (specError) {
            message.error(specError);
            return;
        }
        const generationConfig = buildGenerationConfig(
            effectiveConfig,
            sourceNode,
            mode,
            mode === "image" || mode === "audio" ? getGenerationResourceNodes(nodeId, nodesRef.current, connectionsRef.current) : [],
        );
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
        // 外层与执行器内层共享同一套 videoSupportsDraftFinalize 能力判定：仅在当前模型支持样片时才走样片兄弟节点路径。
        const videoCapability =
            mode === "video"
                ? catalogVideoCapability(
                      generationConfig,
                      generationConfig.model,
                      generationConfig.videoChannelId || generationConfig.activeChannelId,
                  )
                : null;
        const isCreateDraftSibling =
            mode === "video" &&
            !workflowRun &&
            videoSupportsDraftFinalize(videoCapability) &&
            generationConfig.videoMode === "draft" &&
            Boolean(sourceNode?.metadata?.content || sourceNode?.metadata?.storageKey);
        const reuseInPlace = !isCreateDraftSibling && Boolean(mediaType && canGenerateMediaInPlace(sourceNode, mediaType, outputCount));
        const overwriteExisting = reuseInPlace;
        // 清空旧媒体前保存运行时快照（不落库），失败/取消/停止后恢复旧结果。
        const replacedMedia = overwriteExisting ? snapshotReplacedMedia(sourceNode) : undefined;
        // 准备/运行请求版本统一由 shared/generation-runtime 登记（不再使用独立 Symbol 版本）。
        const runningRequest = generationRuntime.begin(`${projectId}:${nodeId}`).version;
        runningRequestRef.current = runningRequest;
        setRunningNodeId(nodeId);
        const preparingRun: CanvasNodeTaskRun | undefined = overwriteExisting ? nodeTaskRunsRef.current.get(nodeId) || { id: "", controller: new AbortController() } : undefined;
        if (preparingRun) {
            preparingRun.preparing = runningRequest;
            if (replacedMedia) preparingRun.previousMedia = replacedMedia;
            nodeTaskRunsRef.current.set(nodeId, preparingRun);
        }
        const sourceTextContent = sourceNode?.type === CanvasNodeType.Text ? sourceNode.metadata?.content?.trim() || "" : "";
        const editingTextNode = mode === "text" && Boolean(sourceTextContent) && !overwriteExisting;
        const generationContext = await hydrateNodeGenerationContext(
            buildNodeGenerationContext(nodeId, nodesRef.current, connectionsRef.current, editingTextNode ? `请根据要求修改以下文本。\n\n原文：\n${sourceTextContent}\n\n修改要求：\n${prompt}` : prompt),
            bakeColorGrade,
        );
        const effectivePrompt = generationContext.prompt.trim();
        const rawPrompt = prompt.trim();
        const markSourceStatus = !isCanvasImageNodeType(sourceNode?.type) && !editingTextNode && !isCreateDraftSibling;
        const statusPrompt = rawPrompt || prompt;
        if (!effectivePrompt && (mode === "text" || (mode === "audio" && !workflowRun))) {
            if (runningRequestRef.current === runningRequest) setRunningNodeId(null);
            return;
        }
        const textTaskId = mode === "text" ? `client_text_task_${nanoid()}` : "";
        const run: CanvasGenerationRun = {
            nodeId, mode, prompt, sourceNode, generationConfig, workflowRun, overwriteExisting, runningRequest, preparingRun, generationContext, effectivePrompt, requestPrompt: effectivePrompt, markSourceStatus, editingTextNode,
            generationStartedAt: Date.now(),
            textTaskId,
            pendingChildIds: [],
            submittedTask: {},
            ...(replacedMedia ? { replacedMedia } : {}),
        };
        try {
            if (mode === "image" && !isPanoramaNodeType(sourceNode?.type)) {
                run.requestPrompt = decorateImageGenerationPrompt(effectivePrompt, sourceNode);
            }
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
                    ...(mode === "text" && sourceNode?.type === CanvasNodeType.Text ? { richText: undefined } : {}),
                    ...(overwriteExisting ? { ...mediaVersionFieldsBeforeReplace(sourceNode), content: undefined, storageKey: "", assetId: undefined } : {}),
                    status: NODE_STATUS_LOADING, startedAt: run.generationStartedAt,
                    durationMs: undefined, errorDetails: undefined, generationFailure: undefined,
                },
            } : node));
            if (mode === "image") {
                await executeImageGeneration(host, run);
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
                    const failedMetadata = { ...node.metadata, status: NODE_STATUS_ERROR, errorDetails, generationFailure: generationFailure(error, rawPrompt || effectivePrompt) };
                    const restoredMetadata = node.id === nodeId ? restoreReplacedMedia(failedMetadata, replacedMedia) ?? restoreMediaFromCurrentVersion(failedMetadata) : failedMetadata;
                    return { ...node, metadata: restoredMetadata || failedMetadata };
                });
            });
        } finally {
            if (replacedMedia) {
                // 取消/停止后恢复旧媒体可见；成功结果已有新媒体时 restoreReplacedMedia 不改动。
                setNodes((prev) => prev.map((node) => {
                    if (node.id !== nodeId || node.metadata?.status !== "stopped") return node;
                    const restored = restoreReplacedMedia(node.metadata, replacedMedia) ?? restoreMediaFromCurrentVersion(node.metadata);
                    return restored && restored !== node.metadata ? { ...node, metadata: restored } : node;
                }));
            }
            if (runningRequestRef.current === runningRequest) setRunningNodeId(null);
        }
    }, [bakeColorGrade, connectionsRef, effectiveConfig, generationRuntime, handleStopNode, hostOf, isAiConfigReady, isNodeTaskActive, message, nodeTaskRunsRef, nodesRef, openConfigDialog, projectId, runningRequestRef, setNodes, setRunningNodeId]);

    const submitRetry = useCallback(async (node: CanvasNodeData, intent: GenerationRunIntent = "retry"): Promise<GenerationSubmitReceipt> => {
        if (node.type === CanvasNodeType.Video && !node.metadata?.videoDraft && node.metadata?.videoDraftSourceTaskId) {
            const previousTaskId = node.metadata?.taskId;
            await upgradeVideoDraftInPlace(node, node.metadata.videoDraftResolution || node.metadata.vquality || "");
            const liveDraft = nodesRef.current.find((item) => item.id === node.id);
            if (!liveDraft || liveDraft.metadata?.status === NODE_STATUS_ERROR || liveDraft.metadata?.videoDraftError) {
                return { status: "failed", reason: liveDraft?.metadata?.videoDraftError || liveDraft?.metadata?.errorDetails || "生成失败" };
            }
            if (liveDraft.metadata?.status === NODE_STATUS_LOADING || liveDraft.metadata?.taskId !== previousTaskId || liveDraft.metadata?.videoDraftStage === "final_ready") {
                return { status: "submitted", ...(liveDraft.metadata?.taskId ? { taskId: liveDraft.metadata.taskId } : {}) };
            }
            return { status: "skipped", reason: "未提交新任务" };
        }
        const host = hostOf();
        const parent = nodesRef.current.find((item) => item.id === node.metadata?.batchRootId && item.metadata?.isBatchRoot);
        const sourceNode = parent || findRetrySourceNode(node.id, nodesRef.current, connectionsRef.current) || node;
        const isPanorama = isPanoramaNodeType(node.type);
        const retryMode: CanvasNodeGenerationMode = node.type === CanvasNodeType.Text ? "text" : node.type === CanvasNodeType.Video ? "video" : node.type === CanvasNodeType.Audio ? "audio" : "image";
        const specNode = isPanorama ? node : sourceNode;
        const specError = missingNodeGenerationSpec(specNode);
        if (specError) {
            message.error(specError);
            return { status: "failed", reason: specError };
        }
        const savedImageMetadata = isCanvasImageNodeType(node.type) ? { ...parent?.metadata, ...node.metadata } : undefined;
        const useCurrentImageInputs = intent === "recompute" || (node.type === CanvasNodeType.Image && node.metadata?.retryWithCurrentImageInputs === true);
        const useSavedImageMetadata = intent !== "recompute" && Boolean(savedImageMetadata?.generationType);
        const generationType = useSavedImageMetadata ? savedImageMetadata?.generationType : undefined;
        const retryInputs = useCurrentImageInputs || retryMode === "audio"
            ? getGenerationResourceNodes(sourceNode.id, nodesRef.current, connectionsRef.current)
            : [];
        const builtRetryConfig = buildGenerationConfig(effectiveConfig, specNode, retryMode, retryInputs);
        const nodeWorkflowFieldValues =
            node.metadata?.workflowFieldValues &&
            typeof node.metadata.workflowFieldValues === "object" &&
            !Array.isArray(node.metadata.workflowFieldValues) &&
            Object.keys(node.metadata.workflowFieldValues).length > 0
                ? node.metadata.workflowFieldValues
                : undefined;
        const generationConfig = {
            ...builtRetryConfig,
            ...(builtRetryConfig.workflowFieldValues
                ? {}
                : nodeWorkflowFieldValues
                  ? { workflowFieldValues: { ...nodeWorkflowFieldValues } }
                  : {}),
            count: "1",
        };
        const retryWorkflow = node.type !== CanvasNodeType.Text && canvasUsesWorkflowProvider(generationConfig);
        const batchPrimaryId = retryWorkflow && isCanvasImageNodeType(node.type) && node.metadata?.isBatchRoot ? node.metadata.primaryImageId : undefined;
        const retryTargetId = batchPrimaryId && nodesRef.current.some((item) => item.id === batchPrimaryId) ? batchPrimaryId : node.id;
        const retryBatchRootId = isCanvasImageNodeType(node.type) ? (retryTargetId === node.id ? node.metadata?.batchRootId : node.id) : undefined;
        const retryBatchRoot = retryBatchRootId ? nodesRef.current.find((item) => item.id === retryBatchRootId) : null;
        const retryMirrorsRoot = retryBatchRoot?.metadata?.primaryImageId === retryTargetId;
        if (retryWorkflow && !(useUserStore.getState().user?.id ?? "")) {
            message.error(LOGIN_REQUIRED_MESSAGE);
            return { status: "failed", reason: LOGIN_REQUIRED_MESSAGE };
        }
        if (!isAiConfigReady(generationConfig, generationConfig.model)) {
            openConfigDialog(true);
            return { status: "failed", reason: "模型配置未就绪" };
        }
        const sourceSpec = readNodeGenerationSpec(specNode);
        const rawPrompt = (
            isPanorama
                ? savedImageMetadata?.panoramaSourcePrompt || canvasNodePrompt(sourceNode) || canvasNodePrompt(node) || sourceSpec?.prompt || ""
                : sourceSpec?.prompt || canvasNodePrompt(sourceNode) || canvasNodePrompt(node) || savedImageMetadata?.prompt || ""
        ).trim();
        const hasSpecBindings = Boolean(sourceSpec?.referenceBindings?.length);
        const shouldResolveLiveContext = !useSavedImageMetadata || useCurrentImageInputs || hasSpecBindings;
        const context = shouldResolveLiveContext
            ? await hydrateNodeGenerationContext(
                  buildNodeGenerationContext(sourceNode.id, nodesRef.current, connectionsRef.current, rawPrompt),
                  bakeColorGrade,
              ).catch((error: unknown) => {
                  if (!useCurrentImageInputs && !useSavedImageMetadata) throw error;
                  return null;
              })
            : null;
        const effectivePrompt = (
            isPanorama
                ? savedImageMetadata?.panoramaFinalPrompt || (context?.prompt ? buildPanoramaPrompt(context.prompt.trim(), Boolean(context.referenceImages.length)) : "")
                : context
                    ? context.prompt
                    : savedImageMetadata?.prompt || rawPrompt
        ).trim();
        const retryVideoCap =
            node.type === CanvasNodeType.Video
                ? catalogVideoCapability(
                      generationConfig,
                      generationConfig.model,
                      generationConfig.videoChannelId || generationConfig.activeChannelId,
                  )
                : null;
        const retryVideoDraftMode = Boolean(
            node.type === CanvasNodeType.Video &&
                !retryWorkflow &&
                videoSupportsDraftFinalize(retryVideoCap) &&
                node.metadata?.videoDraft !== false &&
                (generationConfig.videoMode === "draft" || (specNode !== node && node.metadata?.videoDraft === true)),
        );
        const hasRetryVideoRefs = Boolean(
            context &&
                (context.referenceImages.length > 0 ||
                    context.firstFrame ||
                    context.lastFrame ||
                    context.referenceVideos.length > 0 ||
                    context.referenceAudios.length > 0),
        );
        const canRetryDraftReferenceOnly = Boolean(
            retryVideoDraftMode &&
                videoDraftSupportsReferenceOnly(retryVideoCap) &&
                hasRetryVideoRefs &&
                (node.metadata?.videoDraftReferenceOnly === true || !effectivePrompt),
        );
        if (!effectivePrompt && !retryWorkflow && !canRetryDraftReferenceOnly) {
            message.warning("找不到提示词，无法重试");
            return { status: "skipped", reason: "找不到提示词" };
        }
        const effectiveRetryConfig =
            node.type === CanvasNodeType.Video
                ? {
                      ...generationConfig,
                      videoMode: retryVideoDraftMode
                          ? "draft"
                          : generationConfig.videoMode === "draft"
                            ? ""
                            : generationConfig.videoMode,
                  }
                : generationConfig;
        const useReferenceImages = Boolean(context?.referenceImages.length) || (generationType ? generationType === "edit" : false);
        const retryReferenceImages = context
            ? (useReferenceImages ? context.referenceImages : [])
            : useSavedImageMetadata && savedImageMetadata
                ? await resolveMetadataReferences(savedImageMetadata)
                : [];
        if ((useCurrentImageInputs && !context) || (useReferenceImages && !retryReferenceImages)) {
            message.error("参考图片已丢失，无法继续重试");
            setNodes((prev) => prev.map((item) => (item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails: "参考图片已丢失，无法继续重试" } } : item)));
            return { status: "failed", reason: "参考图片已丢失，无法继续重试" };
        }
        const retryImages = retryReferenceImages || [];
        const retrySpecExtras =
            retryMode === "image" || retryMode === "video" || retryMode === "audio"
                ? resolveGenerationSpecExtrasForTarget({
                      mode: retryMode,
                      targetNode: specNode,
                      targetNodeId: retryTargetId,
                      nodes: nodesRef.current,
                      connections: connectionsRef.current,
                      preserveExistingSpec: true,
                      rawPrompt,
                  })
                : undefined;
        const retryContractMetadata =
            !isPanorama && retrySpecExtras && (retryMode === "image" || retryMode === "video" || retryMode === "audio")
                ? metadataFromConfig(retryMode, rawPrompt, effectiveRetryConfig, retrySpecExtras)
                : {};
        const admission = generationRunAdmission(node, intent);
        const liveTarget = nodesRef.current.find((item) => item.id === node.id && item.metadata?.taskId === node.metadata?.taskId);
        if (!admission.allowed || !liveTarget) return { status: "skipped", reason: admission.reason || "节点状态已变化" };
        const runningRequest = generationRuntime.begin(`${projectId}:${node.id}`).version;
        runningRequestRef.current = runningRequest;
        setRunningNodeId(node.id);
        const retryStartedAt = Date.now();
        const retrySuffix = nanoid();
        const retryVideoTaskId = node.type === CanvasNodeType.Video ? `client_video_task_${retrySuffix}` : "";
        const retryImageTaskId = isCanvasImageNodeType(node.type) ? `client_image_task_${retrySuffix}` : "";
        const retryAudioTaskId = node.type === CanvasNodeType.Audio ? `client_audio_task_${retrySuffix}` : "";
        const retryClientTaskId = retryVideoTaskId || retryImageTaskId || retryAudioTaskId || (node.type === CanvasNodeType.Text ? `client_text_task_${retrySuffix}` : "");
        const replacedMediaById = new Map<string, CanvasReplacedMediaSnapshot>();
        for (const id of new Set([retryTargetId, ...(retryMirrorsRoot && retryBatchRootId ? [retryBatchRootId] : [])])) {
            const snapshot = snapshotReplacedMedia(nodesRef.current.find((item) => item.id === id));
            if (snapshot) replacedMediaById.set(id, snapshot);
        }
        const restoreRetryNodes = (items: CanvasNodeData[]) => items.map((item) => {
            const snapshot = replacedMediaById.get(item.id);
            if (!snapshot) return item;
            const status = item.metadata?.status;
            if (status !== NODE_STATUS_ERROR && status !== "stopped") return item;
            const restored = restoreReplacedMedia(item.metadata, snapshot) ?? restoreMediaFromCurrentVersion(item.metadata);
            return restored && restored !== item.metadata ? { ...item, metadata: restored } : item;
        });
        setNodes((prev) => prev.map((item) => {
            const isRetryTarget = item.id === retryTargetId;
            if (!isRetryTarget && !(retryMirrorsRoot && item.id === retryBatchRootId)) return item;
            const metadata: CanvasNodeMetadata = {
                ...item.metadata,
                ...(isRetryTarget ? retryContractMetadata : {}),
                ...(isRetryTarget && !isPanorama && item.type !== CanvasNodeType.Text
                    ? { prompt: rawPrompt, composerContent: rawPrompt }
                    : {}),
                ...mediaVersionFieldsBeforeReplace(item),
                clientTaskId: isRetryTarget ? retryClientTaskId || undefined : undefined,
                taskBackend: retryWorkflow ? "workflow" : undefined,
                status: NODE_STATUS_LOADING,
                generationFailure: undefined,
                errorDetails: undefined,
                deliveryReceipt: undefined,
                generationEffectKeys: undefined,
                inputSnapshot: undefined,
                content: undefined,
                storageKey: "",
                assetId: undefined,
                startedAt: retryStartedAt,
                taskId: isRetryTarget || (retryMirrorsRoot && !retryWorkflow) ? retryClientTaskId || undefined : undefined,
                ...(item.type === CanvasNodeType.Video
                    ? {
                          mode: retryVideoDraftMode
                              ? "draft"
                              : effectiveRetryConfig.videoMode || undefined,
                          videoDraft: retryVideoDraftMode,
                          videoDraftStage: retryVideoDraftMode ? ("draft_generating" as const) : undefined,
                          videoDraftSourceTaskId: undefined,
                          videoDraftResolution: undefined,
                          videoDraftError: undefined,
                          videoDraftReferenceOnly: canRetryDraftReferenceOnly && !effectivePrompt ? true : undefined,
                      }
                    : {}),
            };
            return { ...item, metadata };
        }));
        const targetSnapshot = replacedMediaById.get(retryTargetId);
        {
            // 每次提交都刷新运行快照（无旧媒体时清除旧快照），供停止/轮询终态失败时恢复当前旧结果。
            const existingRun = nodeTaskRunsRef.current.get(retryTargetId);
            nodeTaskRunsRef.current.set(retryTargetId, {
                id: retryClientTaskId || existingRun?.id || "",
                controller: existingRun?.controller ?? new AbortController(),
                ...(targetSnapshot ? { previousMedia: targetSnapshot } : {}),
            });
        }
        const receiptAfterRun = (): GenerationSubmitReceipt => {
            const live = nodesRef.current.find((item) => item.id === retryTargetId) || nodesRef.current.find((item) => item.id === node.id);
            const run = nodeTaskRunsRef.current.get(retryTargetId) || nodeTaskRunsRef.current.get(node.id);
            const taskId = live?.metadata?.taskId || run?.task?.id || undefined;
            if (!live) return { status: "cancelled", reason: "节点已删除或取消", ...(taskId ? { taskId } : {}) };
            if (live.metadata?.status === NODE_STATUS_ERROR || live.metadata?.status === "stopped") {
                // 失败或取消后确保旧媒体恢复可见（节点保留错误/停止状态与任务信息）。
                setNodes((prev) => restoreRetryNodes(prev));
            }
            if (live.metadata?.status === NODE_STATUS_ERROR) {
                return { status: "failed", reason: live.metadata.errorDetails || "生成失败", ...(taskId ? { taskId } : {}) };
            }
            if (live.metadata?.status === "stopped") return { status: "cancelled", reason: "已取消", ...(taskId ? { taskId } : {}) };
            return { status: "submitted", ...(taskId ? { taskId } : {}) };
        };
        try {
            const requestPrompt =
                isPanorama || !isCanvasImageNodeType(node.type)
                    ? effectivePrompt
                    : decorateImageGenerationPrompt(effectivePrompt, node, savedImageMetadata?.cameraControl);
            if (node.type === CanvasNodeType.Text) {
                if (!context) return { status: "skipped", reason: "缺少文本输入" };
                await executeTextRetry(host, { node, retryClientTaskId, generationConfig, context, prompt: effectivePrompt });
                return receiptAfterRun();
            }
            if (node.type === CanvasNodeType.Video) {
                const processingRetry = videoProcessingRetryMetadata(effectiveConfig, node);
                await executeVideoRetry(host, {
                    node: {
                        ...node,
                        metadata: {
                            ...node.metadata,
                            ...retryContractMetadata,
                            prompt: rawPrompt,
                            composerContent: rawPrompt,
                            videoDraftReferenceOnly: canRetryDraftReferenceOnly && !effectivePrompt ? true : undefined,
                        },
                    },
                    retryVideoTaskId,
                    retryStartedAt,
                    generationConfig: effectiveRetryConfig,
                    retryWorkflow,
                    requestPrompt: canRetryDraftReferenceOnly && !effectivePrompt ? "" : requestPrompt,
                    context,
                    retryImages,
                    videoEditOperation: processingRetry.videoEditOperation || node.metadata?.videoEditOperation,
                    providerOptions: processingRetry.providerOptions,
                });
                return receiptAfterRun();
            }
            if (node.type === CanvasNodeType.Audio) {
                await executeAudioRetry(host, { node, sourceNode, retryAudioTaskId, retryStartedAt, generationConfig, retryWorkflow, requestPrompt: effectivePrompt, rawPrompt, specExtras: retrySpecExtras, context });
                return receiptAfterRun();
            }
            await executeImageRetry(host, {
                node, retryTargetId, retryBatchRootId, retryMirrorsRoot, retryImageTaskId, retryStartedAt, generationConfig, retryWorkflow, requestPrompt, rawPrompt, ...(isPanorama ? { panoramaFinalPrompt: effectivePrompt } : {}), specExtras: retrySpecExtras, isPanorama, useReferenceImages, retryImages, retryMask: context?.mask || undefined, generationType: context ? undefined : generationType, savedImageMetadata, useCurrentImageInputs,
            });
            return receiptAfterRun();
        } catch (error) {
            if (retryClientTaskId && !isNodeTaskActive(retryTargetId, retryClientTaskId)) return { status: "cancelled", reason: "已取消" };
            const errorDetails = error instanceof Error ? error.message : "生成失败";
            message.error(errorDetails);
            if (retryWorkflow && isCanvasImageNodeType(node.type)) {
                const failedTask: CanvasImageTask = { id: retryImageTaskId, source: "workflow", status: "failed", error: { message: errorDetails } };
                setNodes((prev) => applyCanvasImageTaskUpdate(prev, retryTargetId, failedTask, retryStartedAt, { width: node.width, height: node.height }, retryImageTaskId, replacedMediaById.get(retryTargetId), projectId));
                setConnections((prev) => isNodeTaskActive(retryTargetId, retryImageTaskId) ? applyCanvasImageTaskConnections(prev, retryTargetId, failedTask, retryBatchRootId) : prev);
            } else {
                setNodes((prev) => node.type !== CanvasNodeType.Text || (isNodeTaskActive(node.id, retryClientTaskId) && prev.some((item) => item.id === node.id && item.metadata?.clientTaskId === retryClientTaskId)) ? restoreRetryNodes(prev.map((item) => (item.id === retryTargetId || (retryMirrorsRoot && item.id === retryBatchRootId) ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails, generationFailure: generationFailure(error, rawPrompt || effectivePrompt || generationPrompt(node)) } } : item))) : prev);
            }
            return { status: "failed", reason: errorDetails };
        } finally {
            if (replacedMediaById.size) setNodes((prev) => restoreRetryNodes(prev));
            if (runningRequestRef.current === runningRequest) setRunningNodeId(null);
        }
    }, [bakeColorGrade, connectionsRef, effectiveConfig, generationRuntime, hostOf, isAiConfigReady, isNodeTaskActive, message, nodesRef, openConfigDialog, projectId, runningRequestRef, setConnections, setNodes, setRunningNodeId, upgradeVideoDraftInPlace]);

    const executeGenerationTarget = useCallback(async (node: CanvasNodeData, intent: GenerationRunIntent): Promise<GenerationRunReceipt[]> => {
        try {
            return await retryGeneration(node, {
                nodes: () => nodesRef.current,
                inspect: async (id) => (await getGenerationTask(id)).task,
                recover: recoverGenerationTaskMedia,
                patch: (target, patch) => setNodes((prev) => prev.map((item) => item.id === target.id && item.metadata?.taskId === target.metadata?.taskId
                    ? { ...item, metadata: { ...item.metadata, ...patch } } : item)),
                submit: (target) => submitRetry(target, intent),
            }, { intent });
        } catch (error) {
            const reason = error instanceof Error ? error.message : intent === "retry" ? "重试失败" : "重算失败";
            message.error(reason);
            return [{ nodeId: node.id, intent, status: "failed", reason }];
        }
    }, [message, nodesRef, setNodes, submitRetry]);

    const executeRetry = useCallback((node: CanvasNodeData) => executeGenerationTarget(node, "retry"), [executeGenerationTarget]);
    const recomputeNode = useCallback((node: CanvasNodeData) => executeGenerationTarget(node, "recompute"), [executeGenerationTarget]);

    const executeImageAngle = useCallback((node: CanvasNodeData, params: CanvasImageAngleParams) => runImageAngle(hostOf(), node, params), [hostOf]);
    const executeImageLighting = useCallback(
        (node: CanvasNodeData, options: CanvasImageLightingOptions, prompt: string) => runImageLighting(hostOf(), node, options, prompt),
        [hostOf],
    );
    const executeImageEmotion = useCallback(
        (node: CanvasNodeData, payload: PortraitEmotionPayload) => runImageEmotion(hostOf(), node, payload, compositeEmotion),
        [compositeEmotion, hostOf],
    );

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
        compositeEmotion,
    });

    return { executeGeneration, upgradeVideoDraftInPlace, executeRetry, recomputeNode, executeImageAngle, executeImageLighting, executeImageEmotion, syncRunningCanvasTasks };
}
