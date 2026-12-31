import { nanoid } from "nanoid";

import { metadataFromConfig, type GenerationSpecExtras } from "@/features/canvas/lib/generation-contract";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import {
    catalogVideoCapability,
    formatVideoResolutionLabel,
    videoDraftSupportsReferenceOnly,
    videoSupportsDraftFinalize,
} from "@/shared/lib/catalog-capability";
import { createCanvasAudioTask, type CanvasAudioTask } from "@/shared/api/audio";
import { createVideoGenerationTask, type VideoResponse } from "@/shared/api/video";
import { refreshCurrentUser } from "@/shared/auth/auth-session";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";

import { resolveGenerationSpecExtrasForTarget, type NodeGenerationContext } from "./canvas-generation-context";
import {
    applyCanvasAudioTaskUpdate,
    applyCanvasVideoTaskUpdate,
    applyGenerationTaskResultToNodes,
    submitCanvasWorkflowTask,
    workflowAudioTask,
    workflowVideoTask,
    type VideoDraftPreviousMediaSnapshot,
} from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./canvas-generation-executor-types";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { nodeSizeFromRatio } from "./utils/canvas-node-size";
import { buildGenerationNodeTitle, manualNodeTitle } from "@/features/canvas/lib/canvas-generation-title";
import { copyIncomingResourceConnections, generationResultReferenceConnections } from "./utils/canvas-resource-references";
import { buildCanvasVideoSnapshot } from "./canvas-video-request";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;

function referenceUrl(image: ReferenceImage) {
    return image.storageKey || image.url || (!image.dataUrl.startsWith("data:") ? image.dataUrl : undefined);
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

function buildAudioGenerationMetadata(config: AiConfig, sourceMetadata?: CanvasNodeMetadata): CanvasNodeMetadata {
    return {
        model: config.model,
        channelId: config.audioChannelId || config.activeChannelId,
        audioVoice: config.audioVoice,
        audioFormat: config.audioFormat,
        audioSpeed: config.audioSpeed,
        audioInstructions: config.audioInstructions,
        audioMode: config.audioMode,
        referenceAudioNodeId: sourceMetadata?.referenceAudioNodeId,
        referenceAudioSlot: sourceMetadata?.referenceAudioSlot,
        audioVoiceBindings: sourceMetadata?.audioVoiceBindings,
    };
}

/** 终态任务落盘后统一刷新用户算力余额（静默吞掉网络抖动，不干扰画布落盘）。 */
async function refreshUserBalanceSilently() {
    await refreshCurrentUser().catch(() => undefined);
}

async function commitVideoResult(host: CanvasGenerationHost, input: {
    nodeId: string;
    task: VideoResponse;
    config: AiConfig;
    startedAt: number;
    fallbackSize: { width: number; height: number };
    clientTaskId: string;
    fallbackPreviousMedia?: VideoDraftPreviousMediaSnapshot;
}) {
    if (!host.isNodeTaskActive(input.nodeId, input.clientTaskId)) return;
    await applyGenerationTaskResultToNodes({
        runtime: host.generationRuntime,
        nodeId: input.nodeId,
        canvasId: host.projectId,
        task: input.task,
        kind: "video",
        generation: generationFromConfig(input.config, Date.now() - input.startedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) =>
            host.isNodeTaskActive(input.nodeId, input.clientTaskId)
                ? applyCanvasVideoTaskUpdate(
                      nodes,
                      input.nodeId,
                      ready,
                      input.config,
                      input.startedAt,
                      input.fallbackSize,
                      input.clientTaskId,
                      host.nodeTaskRunsRef.current.get(input.nodeId)?.previousMedia ?? input.fallbackPreviousMedia,
                      host.projectId,
                  )
                : nodes,
    });
    await refreshUserBalanceSilently();
}

async function commitAudioResult(host: CanvasGenerationHost, input: {
    nodeId: string;
    task: CanvasAudioTask;
    config: AiConfig;
    startedAt: number;
    clientTaskId: string;
    prepareNodes?: (nodes: CanvasNodeData[]) => CanvasNodeData[];
}) {
    if (!host.isNodeTaskActive(input.nodeId, input.clientTaskId)) return;
    await refreshUserBalanceSilently();
    await applyGenerationTaskResultToNodes({
        runtime: host.generationRuntime,
        nodeId: input.nodeId,
        canvasId: host.projectId,
        task: input.task,
        kind: "audio",
        generation: generationFromConfig(input.config, Date.now() - input.startedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) =>
            host.isNodeTaskActive(input.nodeId, input.clientTaskId)
                ? applyCanvasAudioTaskUpdate(
                      input.prepareNodes ? input.prepareNodes(nodes) : nodes,
                      input.nodeId,
                      ready,
                      input.startedAt,
                      input.clientTaskId,
                      host.nodeTaskRunsRef.current.get(input.nodeId)?.previousMedia,
                      host.projectId,
                  )
                : nodes,
    });
}

function canvasVideoSnapshotError(issues: ReadonlyArray<{ level: string; message: string }>) {
    return issues.find((issue) => issue.level === "error")?.message || "视频输入校验失败";
}

function warnCanvasVideoIssues(host: CanvasGenerationHost, issues: ReadonlyArray<{ level: string; message: string }>) {
    for (const issue of issues) {
        if (issue.level === "warning") host.message.warning(issue.message);
    }
}

async function runVideoGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, requestPrompt, generationStartedAt, overwriteExisting, runningRequest } = run;
    const rawPrompt = prompt.trim();
    const planned = buildCanvasVideoSnapshot({
        config: generationConfig,
        node: sourceNode,
        context: generationContext,
        workflow: Boolean(workflowRun),
        prompt: requestPrompt,
        requirePrompt: false,
    });
    warnCanvasVideoIssues(host, planned.issues);
    if (!planned.snapshot) throw new Error(canvasVideoSnapshotError(planned.issues));
    const snapshot = planned.snapshot;
    const videoCap = catalogVideoCapability(
        snapshot.config,
        snapshot.config.model,
        snapshot.config.videoChannelId || snapshot.config.activeChannelId,
    );
    const draftMode =
        !workflowRun &&
        videoSupportsDraftFinalize(videoCap) &&
        snapshot.config.videoMode === "draft";
    const videoGenerationConfig = draftMode ? { ...snapshot.config, videoMode: "draft" } : snapshot.config;
    const firstFrame = snapshot.firstFrame || null;
    const lastFrame = snapshot.lastFrame || null;
    const videoReferenceImages = snapshot.references;
    const hasVideoRefs =
        videoReferenceImages.length +
            (firstFrame ? 1 : 0) +
            (lastFrame ? 1 : 0) +
            snapshot.videoReferences.length +
            snapshot.audioReferences.length >
        0;
    const sourcePromptEmpty = !sourceNode?.metadata?.composerContent?.trim() && !sourceNode?.metadata?.prompt?.trim();
    const videoDraftReferenceOnly =
        draftMode &&
        videoDraftSupportsReferenceOnly(videoCap) &&
        hasVideoRefs &&
        (sourceNode?.metadata?.videoDraftReferenceOnly === true ||
            (sourcePromptEmpty && (!effectivePrompt || effectivePrompt === "生成样片")));
    const spec = nodeSizeFromRatio(videoGenerationConfig.size, NODE_DEFAULT_SIZE[CanvasNodeType.Video].width, NODE_DEFAULT_SIZE[CanvasNodeType.Video].height) || NODE_DEFAULT_SIZE[CanvasNodeType.Video];
    const sourceHasVideo = Boolean(sourceNode?.metadata?.content || sourceNode?.metadata?.storageKey);
    const createDraftSibling = Boolean(draftMode && sourceHasVideo);
    const isEmptyVideoNode = !createDraftSibling && sourceNode?.type === CanvasNodeType.Video && (overwriteExisting || !sourceHasVideo);
    const videoId = isEmptyVideoNode ? nodeId : nanoid();
    const clientTaskId = `client_video_task_${nanoid()}`;
    const parent = sourceNode?.position || { x: 0, y: 0 };
    const keptTitle = manualNodeTitle(sourceNode);
    const videoOperationDisplayMode = draftMode ? "draft" : videoGenerationConfig.videoMode;
    const extraVideoConnections = isEmptyVideoNode
        ? []
        : sourceNode?.type === CanvasNodeType.Video && sourceHasVideo
            ? copyIncomingResourceConnections(nodeId, videoId, host.connectionsRef.current, nanoid)
            : [{ id: nanoid(), fromNodeId: nodeId, toNodeId: videoId }];
    const videoSpecExtras = resolveGenerationSpecExtrasForTarget({
        mode: "video",
        targetNode: isEmptyVideoNode ? sourceNode : undefined,
        targetNodeId: videoId,
        nodes: host.nodesRef.current,
        connections: [...host.connectionsRef.current, ...extraVideoConnections],
        preserveExistingSpec: isEmptyVideoNode,
        rawPrompt,
    });
    const videoNode: CanvasNodeData = {
        id: videoId,
        type: CanvasNodeType.Video,
        title: isEmptyVideoNode && overwriteExisting ? (keptTitle ?? sourceNode.title) : buildGenerationNodeTitle(rawPrompt || effectivePrompt, "Generated Video"),
        position: isEmptyVideoNode ? sourceNode.position : { x: parent.x + (sourceNode?.width || spec.width) + 96, y: parent.y },
        width: isEmptyVideoNode ? sourceNode.width : spec.width,
        height: isEmptyVideoNode ? sourceNode.height : spec.height,
        metadata: {
            prompt: rawPrompt,
            status: NODE_STATUS_LOADING,
            model: videoGenerationConfig.model,
            channelId: videoGenerationConfig.videoChannelId || videoGenerationConfig.activeChannelId,
            taskBackend: workflowRun ? "workflow" : undefined,
            size: videoGenerationConfig.size,
            seconds: videoGenerationConfig.videoSeconds,
            vquality: videoGenerationConfig.vquality,
            mode: videoOperationDisplayMode,
            negativePrompt: videoGenerationConfig.videoNegativePrompt,
            multiShot: videoGenerationConfig.videoMultiShot,
            shotType: videoGenerationConfig.videoShotType,
            generateAudio: videoGenerationConfig.videoGenerateAudio,
            characterOrientation: videoGenerationConfig.videoCharacterOrientation,
            watermark: videoGenerationConfig.videoWatermark,
            references: generationReferenceUrls({ ...generationContext, referenceImages: videoReferenceImages, referenceVideos: snapshot.videoReferences, referenceAudios: snapshot.audioReferences, firstFrame, lastFrame }),
            firstFrameNodeId: sourceNode?.metadata?.firstFrameNodeId,
            firstFrameSlotId: sourceNode?.metadata?.firstFrameSlotId,
            lastFrameNodeId: sourceNode?.metadata?.lastFrameNodeId,
            lastFrameSlotId: sourceNode?.metadata?.lastFrameSlotId,
            startedAt: generationStartedAt,
            clientTaskId,
            taskId: clientTaskId,
            videoDraft: draftMode,
            videoDraftStage: draftMode ? "draft_generating" : undefined,
            videoDraftSourceTaskId: undefined,
            videoDraftResolution: undefined,
            videoDraftError: undefined,
            videoDraftReferenceOnly: videoDraftReferenceOnly ? true : undefined,
            ...metadataFromConfig("video", rawPrompt, videoGenerationConfig, videoSpecExtras),
            ...(isEmptyVideoNode && (Boolean(keptTitle) || sourceNode.metadata?.manualTitle) ? { manualTitle: true } : {}),
        },
    };
    run.pendingChildIds.push(videoId);
    host.setNodes((prev) =>
        isEmptyVideoNode
            ? prev.map((node) => (node.id === nodeId ? { ...node, ...videoNode, title: overwriteExisting ? (keptTitle ?? node.title) : videoNode.title, ...(overwriteExisting ? { position: node.position, width: node.width, height: node.height, metadata: { ...node.metadata, ...videoNode.metadata, taskBackend: undefined, ...(Boolean(keptTitle) || node.metadata?.manualTitle ? { manualTitle: true } : {}) } } : {}) } : node))
            : createDraftSibling
              ? [...prev, videoNode]
              : [...prev.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS } } : node)), videoNode],
    );
    if (!isEmptyVideoNode) {
        host.setConnections((prev) => [...prev, ...extraVideoConnections]);
    }
    run.submittedTask.current = { nodeId: videoId, id: clientTaskId };
    const videoTask = await host.submitNodeTask(videoId, clientTaskId, async (signal, onServerTask) => workflowRun
        ? await workflowVideoTask(await submitCanvasWorkflowTask(videoGenerationConfig, "video", snapshot.text, [firstFrame, ...videoReferenceImages, lastFrame].filter((image): image is ReferenceImage => Boolean(image)), snapshot.videoReferences, snapshot.audioReferences, videoId, host.projectId, clientTaskId, () => onServerTask("workflow"), signal))
        : (await createVideoGenerationTask(videoGenerationConfig, snapshot.text, { references: videoReferenceImages, firstFrame, lastFrame, videoReferences: snapshot.videoReferences, audioReferences: snapshot.audioReferences }, undefined, { signal, onServerTask, clientTaskId, source: "canvas", sourceId: host.projectId, nodeId: videoId, ...(videoDraftReferenceOnly ? { videoDraftReferenceOnly: true } : {}) })).task, overwriteExisting ? runningRequest : undefined);
    await commitVideoResult(host, { nodeId: videoId, task: videoTask, config: videoGenerationConfig, startedAt: generationStartedAt, fallbackSize: spec, clientTaskId });
}

export async function executeVideoGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    await runVideoGeneration(host, run);
}

/** 原地将样片视频节点升级为指定分辨率的正式成片（复用同一节点 ID，原样片已记录在 mediaVersions）。 */
export async function executeVideoDraftUpgradeInPlace(
    host: CanvasGenerationHost,
    input: {
        node: CanvasNodeData;
        clientTaskId: string;
        startedAt: number;
        upgradeConfig: AiConfig;
        sourceDraftTaskId: string;
        finalizeResolution: string;
        runningRequest: number;
        previousMedia: VideoDraftPreviousMediaSnapshot;
    },
) {
    const { node, clientTaskId, startedAt, upgradeConfig, sourceDraftTaskId, finalizeResolution, runningRequest, previousMedia } = input;
    const resolutionLabel = formatVideoResolutionLabel(finalizeResolution);
    const promptText = node.metadata?.prompt?.trim() || (resolutionLabel ? `生成 ${resolutionLabel} 成片` : "生成成片");
    const videoTask = await host.submitNodeTask(
        node.id,
        clientTaskId,
        async (signal, onServerTask) =>
            (
                await createVideoGenerationTask(
                    upgradeConfig,
                    promptText,
                    {},
                    undefined,
                    {
                        signal,
                        onServerTask,
                        clientTaskId,
                        source: "canvas",
                        sourceId: host.projectId,
                        nodeId: node.id,
                        draftTaskId: sourceDraftTaskId,
                        finalizeResolution,
                    },
                )
            ).task,
        runningRequest,
    );
    await commitVideoResult(host, {
        nodeId: node.id,
        task: videoTask,
        config: upgradeConfig,
        startedAt,
        fallbackSize: { width: node.width, height: node.height },
        clientTaskId,
        fallbackPreviousMedia: previousMedia,
    });
}

export async function executeAudioGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, workflowRun, generationContext, effectivePrompt, generationStartedAt, overwriteExisting, runningRequest, preparingRun } = run;
    const rawPrompt = prompt.trim();
    const workflowAudios = workflowRun ? generationContext.referenceAudios : [];
    if (preparingRun?.preparing === runningRequest) delete preparingRun.preparing;
    const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
    const isEmptyAudioNode = sourceNode?.type === CanvasNodeType.Audio && (overwriteExisting || (!sourceNode.metadata?.content && !sourceNode.metadata?.storageKey));
    const audioId = isEmptyAudioNode ? nodeId : nanoid();
    const clientAudioTaskId = `client_audio_task_${nanoid()}`;
    const parent = sourceNode?.position || { x: 0, y: 0 };
    const keptTitle = manualNodeTitle(sourceNode);
    const includeSource = generationContext.referenceImages.some((image) => image.id === nodeId) || generationContext.referenceAudios.some((audio) => audio.id === nodeId) || generationContext.referenceVideos.some((video) => video.id === nodeId);
    const extraAudioConnections = isEmptyAudioNode
        ? []
        : generationResultReferenceConnections(nodeId, audioId, host.nodesRef.current, host.connectionsRef.current, nanoid, { includeSource });
    const audioSpecExtras = resolveGenerationSpecExtrasForTarget({
        mode: "audio",
        targetNode: isEmptyAudioNode ? sourceNode : undefined,
        targetNodeId: audioId,
        nodes: host.nodesRef.current,
        connections: [...host.connectionsRef.current, ...extraAudioConnections],
        preserveExistingSpec: isEmptyAudioNode,
        rawPrompt,
    });
    const audioNode: CanvasNodeData = {
        id: audioId,
        type: CanvasNodeType.Audio,
        title: isEmptyAudioNode && overwriteExisting ? (keptTitle ?? sourceNode.title) : buildGenerationNodeTitle(rawPrompt || effectivePrompt, "Generated Audio"),
        position: isEmptyAudioNode ? sourceNode.position : { x: parent.x + (sourceNode?.width || spec.width) + 96, y: parent.y + ((sourceNode?.height || spec.height) - spec.height) / 2 },
        width: isEmptyAudioNode ? sourceNode.width : spec.width,
        height: isEmptyAudioNode ? sourceNode.height : spec.height,
        metadata: { prompt: rawPrompt, status: NODE_STATUS_LOADING, startedAt: generationStartedAt, clientTaskId: clientAudioTaskId, taskId: clientAudioTaskId, ...buildAudioGenerationMetadata(generationConfig, sourceNode?.metadata), ...metadataFromConfig("audio", rawPrompt, generationConfig, audioSpecExtras), taskBackend: workflowRun ? "workflow" : undefined, ...(isEmptyAudioNode && (Boolean(keptTitle) || sourceNode.metadata?.manualTitle) ? { manualTitle: true } : {}) },
    };
    run.pendingChildIds.push(audioId);
    host.setNodes((prev) => (isEmptyAudioNode ? prev.map((node) => (node.id === nodeId ? { ...node, ...audioNode, title: overwriteExisting ? (keptTitle ?? node.title) : audioNode.title, ...(overwriteExisting ? { position: node.position, width: node.width, height: node.height, metadata: { ...node.metadata, ...audioNode.metadata, taskBackend: undefined, ...(Boolean(keptTitle) || node.metadata?.manualTitle ? { manualTitle: true } : {}) } } : {}) } : node)) : [...prev.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS } } : node)), audioNode]));
    if (!isEmptyAudioNode) host.setConnections((prev) => [...prev, ...extraAudioConnections]);
    run.submittedTask.current = { nodeId: audioId, id: clientAudioTaskId };
    const task = await host.submitNodeTask(audioId, clientAudioTaskId, async (signal, onServerTask) => workflowRun
        ? await workflowAudioTask(await submitCanvasWorkflowTask(generationConfig, "audio", effectivePrompt, [], [], workflowAudios, audioId, host.projectId, clientAudioTaskId, () => onServerTask("workflow"), signal))
        : await createCanvasAudioTask(generationConfig, effectivePrompt, { signal, onServerTask, nodeId: audioId, sourceId: host.projectId, clientTaskId: clientAudioTaskId, referenceImages: generationContext.referenceImages, referenceAudios: generationContext.referenceAudios, metadata: sourceNode?.metadata }), overwriteExisting ? runningRequest : undefined);
    await commitAudioResult(host, {
        nodeId: audioId,
        task,
        config: generationConfig,
        startedAt: generationStartedAt,
        clientTaskId: clientAudioTaskId,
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
    videoEditOperation?: string;
    providerOptions?: Record<string, Record<string, unknown>>;
}) {
    const planned = buildCanvasVideoSnapshot({
        config: input.generationConfig,
        node: input.node,
        context: input.context,
        workflow: input.retryWorkflow,
        prompt: input.requestPrompt,
        operationOverride: input.videoEditOperation,
        referenceImages: input.retryImages,
        requirePrompt: false,
    });
    warnCanvasVideoIssues(host, planned.issues);
    if (!planned.snapshot) throw new Error(canvasVideoSnapshotError(planned.issues));
    const snapshot = planned.snapshot;
    const videoGenerationConfig = snapshot.config;
    const firstFrame = snapshot.firstFrame || null;
    const lastFrame = snapshot.lastFrame || null;
    const videoCap = catalogVideoCapability(
        videoGenerationConfig,
        videoGenerationConfig.model,
        videoGenerationConfig.videoChannelId || videoGenerationConfig.activeChannelId,
    );
    const hasVideoRefs =
        snapshot.references.length +
            (firstFrame ? 1 : 0) +
            (lastFrame ? 1 : 0) +
            snapshot.videoReferences.length +
            snapshot.audioReferences.length >
        0;
    const videoDraftReferenceOnly = Boolean(
        !input.retryWorkflow &&
            videoGenerationConfig.videoMode === "draft" &&
            videoDraftSupportsReferenceOnly(videoCap) &&
            hasVideoRefs &&
            (input.node.metadata?.videoDraftReferenceOnly === true || !input.requestPrompt.trim()),
    );
    const task = await host.submitNodeTask(input.node.id, input.retryVideoTaskId, async (signal, onServerTask) => input.retryWorkflow
        ? await workflowVideoTask(await submitCanvasWorkflowTask(videoGenerationConfig, "video", snapshot.text, [firstFrame, ...snapshot.references, lastFrame].filter((image): image is ReferenceImage => Boolean(image)), snapshot.videoReferences, snapshot.audioReferences, input.node.id, host.projectId, input.retryVideoTaskId, () => onServerTask("workflow"), signal))
        : (await createVideoGenerationTask(videoGenerationConfig, snapshot.text, { references: snapshot.references, firstFrame, lastFrame, videoReferences: snapshot.videoReferences, audioReferences: snapshot.audioReferences }, undefined, { signal, onServerTask, clientTaskId: input.retryVideoTaskId, source: "canvas", sourceId: host.projectId, nodeId: input.node.id, providerOptions: input.providerOptions, ...(videoDraftReferenceOnly ? { videoDraftReferenceOnly: true } : {}) })).task);
    await commitVideoResult(host, { nodeId: input.node.id, task, config: videoGenerationConfig, startedAt: input.retryStartedAt, fallbackSize: { width: input.node.width, height: input.node.height }, clientTaskId: input.retryVideoTaskId });
}

export async function executeAudioRetry(host: CanvasGenerationHost, input: {
    node: CanvasNodeData;
    sourceNode: CanvasNodeData;
    retryAudioTaskId: string;
    retryStartedAt: number;
    generationConfig: AiConfig;
    retryWorkflow: boolean;
    requestPrompt: string;
    rawPrompt: string;
    specExtras?: GenerationSpecExtras;
    context: NodeGenerationContext | null;
}) {
    const workflowAudios = input.retryWorkflow ? input.context?.referenceAudios || [] : [];
    const task = await host.submitNodeTask(input.node.id, input.retryAudioTaskId, async (signal, onServerTask) => input.retryWorkflow
        ? await workflowAudioTask(await submitCanvasWorkflowTask(input.generationConfig, "audio", input.requestPrompt, [], [], workflowAudios, input.node.id, host.projectId, input.retryAudioTaskId, () => onServerTask("workflow"), signal))
        : await createCanvasAudioTask(input.generationConfig, input.requestPrompt, { signal, onServerTask, nodeId: input.node.id, sourceId: host.projectId, clientTaskId: input.retryAudioTaskId, referenceImages: input.context?.referenceImages, referenceAudios: input.context?.referenceAudios, metadata: input.sourceNode.metadata }));
    const contractMeta = metadataFromConfig("audio", input.rawPrompt, input.generationConfig, input.specExtras);
    await commitAudioResult(host, {
        nodeId: input.node.id,
        task,
        config: input.generationConfig,
        startedAt: input.retryStartedAt,
        clientTaskId: input.retryAudioTaskId,
        prepareNodes: (nodes) =>
            nodes.map((item) =>
                item.id === input.node.id
                    ? {
                          ...item,
                          metadata: {
                              ...item.metadata,
                              ...contractMeta,
                              prompt: input.rawPrompt,
                              composerContent: input.rawPrompt,
                              ...buildAudioGenerationMetadata(input.generationConfig, input.sourceNode.metadata),
                          },
                      }
                    : item,
            ),
    });
}

