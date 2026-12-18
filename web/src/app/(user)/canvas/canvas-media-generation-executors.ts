import { nanoid } from "nanoid";

import { metadataFromConfig } from "@/lib/canvas/generation-contract";
import { generationFromConfig } from "@/lib/asset-generation";
import { catalogVideoCapability, videoSupportsFrameReferences } from "@/lib/catalog-capability";
import { createCanvasAudioTask, type CanvasAudioTask } from "@/services/api/audio";
import { createVideoGenerationTask, type VideoResponse } from "@/services/api/video";
import type { AiConfig } from "@/stores/use-config-store";
import type { ReferenceImage } from "@/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/types/media";

import type { NodeGenerationContext } from "./components/canvas-node-generation";
import {
    applyCanvasAudioTaskUpdate,
    applyCanvasVideoTaskUpdate,
    applyGenerationTaskResultToNodes,
    parseCanvasTaskTime,
    submitCanvasWorkflowTask,
    workflowAudioTask,
    workflowVideoTask,
} from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./use-canvas-generation-executor";
import { NODE_DEFAULT_SIZE } from "./constants";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/types/canvas";
import { nodeSizeFromRatio } from "./utils/canvas-node-size";
import { buildGenerationNodeTitle, manualNodeTitle } from "@/lib/canvas/canvas-generation-title";
import { copyIncomingResourceConnections, generationResultReferenceConnections } from "./utils/canvas-resource-references";
import { canvasVideoOperation, canvasVideoReferenceMode } from "./utils/canvas-video-reference-mode";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;

function referenceUrl(image: ReferenceImage) {
    return image.storageKey || image.url || (!image.dataUrl.startsWith("data:") ? image.dataUrl : undefined);
}

function withCanvasVideoAdvancedConfig(config: AiConfig, context: Pick<NodeGenerationContext, "videoMultiPrompt" | "videoElementList">): AiConfig {
    return {
        ...config,
        videoMultiPrompt: context.videoMultiPrompt.length ? context.videoMultiPrompt : config.videoMultiPrompt,
        videoElementList: context.videoElementList.length ? context.videoElementList : config.videoElementList,
    };
}

function generationReferenceUrls(context: { referenceImages: ReferenceImage[]; firstFrame?: ReferenceImage | null; lastFrame?: ReferenceImage | null; referenceVideos: Array<{ storageKey?: string; url?: string }>; referenceAudios?: Array<{ storageKey?: string; url?: string }> }) {
    return [
        context.firstFrame ? referenceUrl(context.firstFrame) : null,
        context.lastFrame ? referenceUrl(context.lastFrame) : null,
        ...context.referenceImages.map(referenceUrl).filter((url): url is string => Boolean(url)),
        ...context.referenceVideos.map((video) => video.storageKey || video.url).filter((url): url is string => Boolean(url)),
        ...(context.referenceAudios || []).map((audio) => audio.storageKey || audio.url).filter((url): url is string => Boolean(url)),
    ].filter((url): url is string => Boolean(url));
}

export function buildAudioGenerationMetadata(config: AiConfig, sourceMetadata?: CanvasNodeMetadata): CanvasNodeMetadata {
    return {
        model: config.model,
        channelId: config.audioChannelId || config.activeChannelId,
        audioVoice: config.audioVoice,
        audioFormat: config.audioFormat,
        audioSpeed: config.audioSpeed,
        audioInstructions: config.audioInstructions,
        audioMode: config.audioMode,
        referenceAudioNodeId: sourceMetadata?.referenceAudioNodeId || sourceMetadata?.mimoVoiceCloneAudioNodeId,
    };
}

async function commitVideoResult(host: CanvasGenerationHost, input: { nodeId: string; task: VideoResponse; config: AiConfig; startedAt: number; fallbackSize: { width: number; height: number }; clientTaskId: string }) {
    if (!host.isNodeTaskActive(input.nodeId, input.clientTaskId)) return;
    await applyGenerationTaskResultToNodes({
        nodeId: input.nodeId,
        canvasId: host.projectId,
        task: input.task,
        kind: "video",
        generation: generationFromConfig(input.config, Date.now() - input.startedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) => host.isNodeTaskActive(input.nodeId, input.clientTaskId) ? applyCanvasVideoTaskUpdate(nodes, input.nodeId, ready, input.config, input.startedAt, input.fallbackSize, input.clientTaskId) : nodes,
    });
}

async function runVideoGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, requestPrompt, generationStartedAt, overwriteExisting, runningRequest, draftTaskId } = run;
    const videoOperation = canvasVideoOperation(sourceNode, {
        textCount: generationContext.textCount,
        imageCount: generationContext.imageCount + (generationContext.firstFrame ? 1 : 0) + (generationContext.lastFrame ? 1 : 0),
        referenceImageCount: generationContext.referenceImages.length,
        videoCount: generationContext.videoCount,
        audioCount: generationContext.audioCount,
        characterCount: 0,
    });
    const videoGenerationConfig = {
        ...(workflowRun ? generationConfig : withCanvasVideoAdvancedConfig(generationConfig, generationContext)),
        ...(videoOperation ? { videoMode: videoOperation } : {}),
    };
    const videoRefMode = canvasVideoReferenceMode(sourceNode, generationContext.imageCount + generationContext.videoCount + generationContext.audioCount > 0 || Boolean(generationContext.firstFrame || generationContext.lastFrame));
    const frameReferencesEnabled = videoRefMode === "frames" && (Boolean(workflowRun) || videoSupportsFrameReferences(catalogVideoCapability(videoGenerationConfig, videoGenerationConfig.model, videoGenerationConfig.videoChannelId)));
    const firstFrame = frameReferencesEnabled ? generationContext.firstFrame : null;
    const lastFrame = frameReferencesEnabled ? generationContext.lastFrame : null;
    const videoReferenceImages = frameReferencesEnabled ? generationContext.referenceImages : [...generationContext.referenceImages, ...[generationContext.firstFrame, generationContext.lastFrame].filter((image): image is ReferenceImage => Boolean(image))];
    const spec = nodeSizeFromRatio(videoGenerationConfig.size, NODE_DEFAULT_SIZE[CanvasNodeType.Video].width, NODE_DEFAULT_SIZE[CanvasNodeType.Video].height) || NODE_DEFAULT_SIZE[CanvasNodeType.Video];
    const sourceHasVideo = Boolean(sourceNode?.metadata?.content || sourceNode?.metadata?.storageKey);
    const draftMode = videoGenerationConfig.videoMode === "draft" && !draftTaskId;
    const createDraftSibling = Boolean(draftMode && sourceHasVideo);
    const isEmptyVideoNode = !createDraftSibling && sourceNode?.type === CanvasNodeType.Video && (overwriteExisting || !sourceHasVideo);
    const videoId = isEmptyVideoNode ? nodeId : nanoid();
    const clientTaskId = `client_video_task_${nanoid()}`;
    const parent = sourceNode?.position || { x: 0, y: 0 };
    const keptTitle = manualNodeTitle(sourceNode);
    const videoNode: CanvasNodeData = {
        id: videoId,
        type: CanvasNodeType.Video,
        title: isEmptyVideoNode && overwriteExisting ? (keptTitle ?? sourceNode.title) : buildGenerationNodeTitle(effectivePrompt, "Generated Video"),
        position: isEmptyVideoNode ? sourceNode.position : { x: parent.x + (sourceNode?.width || spec.width) + 96, y: parent.y },
        width: isEmptyVideoNode ? sourceNode.width : spec.width,
        height: isEmptyVideoNode ? sourceNode.height : spec.height,
        metadata: { prompt: effectivePrompt, cameraControl: sourceNode?.metadata?.cameraControl, status: NODE_STATUS_LOADING, model: videoGenerationConfig.model, channelId: videoGenerationConfig.videoChannelId || videoGenerationConfig.activeChannelId, taskBackend: workflowRun ? "workflow" : undefined, size: videoGenerationConfig.size, seconds: videoGenerationConfig.videoSeconds, vquality: videoGenerationConfig.vquality, mode: videoGenerationConfig.videoMode, negativePrompt: videoGenerationConfig.videoNegativePrompt, multiShot: videoGenerationConfig.videoMultiShot, shotType: videoGenerationConfig.videoShotType, generateAudio: videoGenerationConfig.videoGenerateAudio, characterOrientation: videoGenerationConfig.videoCharacterOrientation, watermark: videoGenerationConfig.videoWatermark, references: generationReferenceUrls({ ...generationContext, referenceImages: videoReferenceImages, firstFrame, lastFrame }), firstFrameNodeId: sourceNode?.metadata?.firstFrameNodeId, lastFrameNodeId: sourceNode?.metadata?.lastFrameNodeId, klingImageNodeIds: sourceNode?.metadata?.klingImageNodeIds, klingMultiPrompt: sourceNode?.metadata?.klingMultiPrompt, klingElementList: sourceNode?.metadata?.klingElementList, startedAt: generationStartedAt, progress: 0, clientTaskId, videoTaskId: clientTaskId, videoDraft: videoGenerationConfig.videoMode === "draft", videoDraftMode: videoGenerationConfig.videoMode === "draft", videoDraftTaskId: draftTaskId, videoDraftSourceTaskId: draftTaskId, ...metadataFromConfig("video", effectivePrompt, videoGenerationConfig, sourceNode?.metadata?.extra), ...(isEmptyVideoNode && (Boolean(keptTitle) || sourceNode.metadata?.manualTitle) ? { manualTitle: true } : {}) },
    };
    run.pendingChildIds.push(videoId);
    host.setNodes((prev) => (isEmptyVideoNode ? prev.map((node) => (node.id === nodeId ? { ...node, ...videoNode, title: overwriteExisting ? (keptTitle ?? node.title) : videoNode.title, ...(overwriteExisting ? { position: node.position, width: node.width, height: node.height, metadata: { ...node.metadata, ...videoNode.metadata, taskBackend: undefined, ...(Boolean(keptTitle) || node.metadata?.manualTitle ? { manualTitle: true } : {}) } } : {}) } : node)) : [...prev.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS } } : node)), videoNode]));
    if (!isEmptyVideoNode) {
        const isExistingVideoNode = sourceNode?.type === CanvasNodeType.Video && sourceHasVideo;
        host.setConnections((prev) => [...prev, ...(isExistingVideoNode ? copyIncomingResourceConnections(nodeId, videoId, prev, nanoid) : [{ id: nanoid(), fromNodeId: nodeId, toNodeId: videoId }])]);
    }
    run.submittedTask.current = { nodeId: videoId, id: clientTaskId };
    const videoTask = await host.submitNodeTask(videoId, clientTaskId, async (signal, onServerTask) => workflowRun
        ? await workflowVideoTask(await submitCanvasWorkflowTask(videoGenerationConfig, "video", requestPrompt, [firstFrame, ...videoReferenceImages, lastFrame].filter((image): image is ReferenceImage => Boolean(image)), generationContext.referenceVideos, generationContext.referenceAudios, videoId, host.projectId, clientTaskId, () => onServerTask("workflow"), signal))
        : (await createVideoGenerationTask(videoGenerationConfig, requestPrompt, { references: videoReferenceImages, firstFrame, lastFrame, videoReferences: generationContext.referenceVideos, audioReferences: generationContext.referenceAudios }, undefined, { signal, onServerTask, clientTaskId, source: "canvas", sourceId: host.projectId, nodeId: videoId, draftTaskId, videoStartFrameNodeId: sourceNode?.metadata?.videoStartFrameNodeId || sourceNode?.metadata?.firstFrameNodeId, videoEndFrameNodeId: sourceNode?.metadata?.videoEndFrameNodeId || sourceNode?.metadata?.lastFrameNodeId, videoEditOperation: videoOperation })).task, overwriteExisting ? runningRequest : undefined);
    await commitVideoResult(host, { nodeId: videoId, task: videoTask, config: videoGenerationConfig, startedAt: generationStartedAt, fallbackSize: spec, clientTaskId });
}

export async function executeVideoGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    await runVideoGeneration(host, run);
}

export async function executeVideoDraftUpgrade(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    await runVideoGeneration(host, run);
}

export async function executeAudioGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, generationStartedAt, overwriteExisting, runningRequest, preparingRun } = run;
    const workflowAudios = workflowRun ? generationContext.referenceAudios : [];
    if (preparingRun?.preparing === runningRequest) delete preparingRun.preparing;
    const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
    const isEmptyAudioNode = sourceNode?.type === CanvasNodeType.Audio && (overwriteExisting || (!sourceNode.metadata?.content && !sourceNode.metadata?.storageKey));
    const audioId = isEmptyAudioNode ? nodeId : nanoid();
    const clientAudioTaskId = `client_audio_task_${nanoid()}`;
    const parent = sourceNode?.position || { x: 0, y: 0 };
    const keptTitle = manualNodeTitle(sourceNode);
    const includeSource = generationContext.referenceImages.some((image) => image.id === nodeId) || generationContext.referenceAudios.some((audio) => audio.id === nodeId) || generationContext.referenceVideos.some((video) => video.id === nodeId);
    const audioNode: CanvasNodeData = {
        id: audioId,
        type: CanvasNodeType.Audio,
        title: isEmptyAudioNode && overwriteExisting ? (keptTitle ?? sourceNode.title) : buildGenerationNodeTitle(effectivePrompt, "Generated Audio"),
        position: isEmptyAudioNode ? sourceNode.position : { x: parent.x + (sourceNode?.width || spec.width) + 96, y: parent.y + ((sourceNode?.height || spec.height) - spec.height) / 2 },
        width: isEmptyAudioNode ? sourceNode.width : spec.width,
        height: isEmptyAudioNode ? sourceNode.height : spec.height,
        metadata: { prompt: effectivePrompt, status: NODE_STATUS_LOADING, startedAt: generationStartedAt, progress: 0, clientTaskId: clientAudioTaskId, audioTaskId: clientAudioTaskId, ...buildAudioGenerationMetadata(generationConfig, sourceNode?.metadata), ...metadataFromConfig("audio", effectivePrompt, generationConfig), taskBackend: workflowRun ? "workflow" : undefined, ...(isEmptyAudioNode && (Boolean(keptTitle) || sourceNode.metadata?.manualTitle) ? { manualTitle: true } : {}) },
    };
    run.pendingChildIds.push(audioId);
    host.setNodes((prev) => (isEmptyAudioNode ? prev.map((node) => (node.id === nodeId ? { ...node, ...audioNode, title: overwriteExisting ? (keptTitle ?? node.title) : audioNode.title, ...(overwriteExisting ? { position: node.position, width: node.width, height: node.height, metadata: { ...node.metadata, ...audioNode.metadata, taskBackend: undefined, audioTaskResultId: undefined, ...(Boolean(keptTitle) || node.metadata?.manualTitle ? { manualTitle: true } : {}) } } : {}) } : node)) : [...prev.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS } } : node)), audioNode]));
    if (!isEmptyAudioNode) host.setConnections((prev) => [...prev, ...generationResultReferenceConnections(nodeId, audioId, host.nodesRef.current, prev, nanoid, { includeSource })]);
    run.submittedTask.current = { nodeId: audioId, id: clientAudioTaskId };
    const task = await host.submitNodeTask(audioId, clientAudioTaskId, async (signal, onServerTask) => workflowRun
        ? await workflowAudioTask(await submitCanvasWorkflowTask(generationConfig, "audio", effectivePrompt, [], [], workflowAudios, audioId, host.projectId, clientAudioTaskId, () => onServerTask("workflow"), signal))
        : await createCanvasAudioTask(generationConfig, effectivePrompt, { signal, onServerTask, nodeId: audioId, sourceId: host.projectId, clientTaskId: clientAudioTaskId, referenceImages: generationContext.referenceImages, referenceAudios: generationContext.referenceAudios, metadata: sourceNode?.metadata }), overwriteExisting ? runningRequest : undefined);
    if (!host.isNodeTaskActive(audioId, clientAudioTaskId)) return;
    await applyGenerationTaskResultToNodes({
        nodeId: audioId,
        canvasId: host.projectId,
        task,
        kind: "audio",
        generation: generationFromConfig(generationConfig, Date.now() - generationStartedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) => host.isNodeTaskActive(audioId, clientAudioTaskId) ? applyCanvasAudioTaskUpdate(nodes, audioId, ready, generationStartedAt, clientAudioTaskId) : nodes,
    });
}

export async function executeVideoRetry(host: CanvasGenerationHost, input: {
    node: CanvasNodeData;
    retryVideoTaskId: string;
    retryStartedAt: number;
    generationConfig: AiConfig;
    retryWorkflow: boolean;
    requestPrompt: string;
    context: NodeGenerationContext | null;
    retryImages: ReferenceImage[];
}) {
    const videoGenerationConfig = input.retryWorkflow ? input.generationConfig : input.context ? withCanvasVideoAdvancedConfig(input.generationConfig, input.context) : input.generationConfig;
    const frameReferencesEnabled = Boolean(input.retryWorkflow) || videoSupportsFrameReferences(catalogVideoCapability(videoGenerationConfig, videoGenerationConfig.model, videoGenerationConfig.videoChannelId));
    const firstFrame = frameReferencesEnabled ? input.context?.firstFrame || null : null;
    const lastFrame = frameReferencesEnabled ? input.context?.lastFrame || null : null;
    const references = frameReferencesEnabled ? input.retryImages : [...input.retryImages, ...[input.context?.firstFrame, input.context?.lastFrame].filter((image): image is ReferenceImage => Boolean(image))];
    const task = await host.submitNodeTask(input.node.id, input.retryVideoTaskId, async (signal, onServerTask) => input.retryWorkflow
        ? await workflowVideoTask(await submitCanvasWorkflowTask(videoGenerationConfig, "video", input.requestPrompt, [firstFrame, ...references, lastFrame].filter((image): image is ReferenceImage => Boolean(image)), input.context?.referenceVideos || [], input.context?.referenceAudios || [], input.node.id, host.projectId, input.retryVideoTaskId, () => onServerTask("workflow"), signal))
        : (await createVideoGenerationTask(videoGenerationConfig, input.requestPrompt, { references, firstFrame, lastFrame, videoReferences: input.context?.referenceVideos || [], audioReferences: input.context?.referenceAudios || [] }, undefined, { signal, onServerTask, clientTaskId: input.retryVideoTaskId, source: "canvas", sourceId: host.projectId, nodeId: input.node.id })).task);
    await commitVideoResult(host, { nodeId: input.node.id, task, config: videoGenerationConfig, startedAt: input.retryStartedAt, fallbackSize: { width: input.node.width, height: input.node.height }, clientTaskId: input.retryVideoTaskId });
}

export async function executeAudioRetry(host: CanvasGenerationHost, input: {
    node: CanvasNodeData;
    sourceNode: CanvasNodeData;
    retryAudioTaskId: string;
    retryStartedAt: number;
    generationConfig: AiConfig;
    retryWorkflow: boolean;
    prompt: string;
    context: NodeGenerationContext | null;
}) {
    const workflowAudios = input.retryWorkflow ? input.context?.referenceAudios || [] : [];
    const task = await host.submitNodeTask(input.node.id, input.retryAudioTaskId, async (signal, onServerTask) => input.retryWorkflow
        ? await workflowAudioTask(await submitCanvasWorkflowTask(input.generationConfig, "audio", input.prompt, [], [], workflowAudios, input.node.id, host.projectId, input.retryAudioTaskId, () => onServerTask("workflow"), signal))
        : await createCanvasAudioTask(input.generationConfig, input.prompt, { signal, onServerTask, nodeId: input.node.id, sourceId: host.projectId, clientTaskId: input.retryAudioTaskId, referenceImages: input.context?.referenceImages, referenceAudios: input.context?.referenceAudios, metadata: input.sourceNode.metadata }));
    if (!host.isNodeTaskActive(input.node.id, input.retryAudioTaskId)) return;
    await applyGenerationTaskResultToNodes({
        nodeId: input.node.id,
        canvasId: host.projectId,
        task,
        kind: "audio",
        generation: generationFromConfig(input.generationConfig, Date.now() - input.retryStartedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) => host.isNodeTaskActive(input.node.id, input.retryAudioTaskId)
            ? applyCanvasAudioTaskUpdate(nodes.map((item) => (item.id === input.node.id ? { ...item, metadata: { ...item.metadata, prompt: input.prompt, ...buildAudioGenerationMetadata(input.generationConfig, input.sourceNode.metadata) } } : item)), input.node.id, ready, input.retryStartedAt, input.retryAudioTaskId)
            : nodes,
    });
}

export type { ReferenceAudio, ReferenceVideo };
