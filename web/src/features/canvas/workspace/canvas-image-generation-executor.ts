import { metadataFromConfig, type GenerationSpecExtras } from "@/features/canvas/lib/generation-contract";
import { generationFromConfig, withGenerationDuration } from "@/shared/lib/asset-generation";
import { createCanvasImageTask } from "@/shared/runtime-bridge";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";
import { CanvasNodeType, type CanvasImageGenerationType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";

import { applyCanvasImageTaskConnections, applyCanvasImageTaskUpdate, applyGenerationTaskResultToNodes, canvasTaskHasMedia, parseCanvasTaskTime, submitCanvasWorkflowTask, workflowImageTask } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./canvas-generation-executor-types";
import { canvasNodePrompt } from "./utils/canvas-resource-references";
import { isPanoramaNodeType } from "./utils/canvas-panorama";
import { buildImageGenerationMetadata, readMetadataMaskUrl, resolveMetadataMask } from "./canvas-image-generation-shared";
import { executePanoramaGeneration } from "./canvas-panorama-executor";
import { executeImageBatch } from "./canvas-image-batch-executor";
import { setCanvasNodeTaskProgressWithMirror } from "./[id]/hooks/use-canvas-generation-store";

export { findRetrySourceNode, resolveMetadataReferences } from "./canvas-image-generation-shared";
export { executeImageAngle } from "./canvas-image-angle";
export { executeImageLighting } from "./canvas-image-lighting";
export { executeImageEmotion, type CompositeEmotionPort } from "./canvas-image-emotion";

export async function executeImageGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    if (isPanoramaNodeType(run.sourceNode?.type)) {
        await executePanoramaGeneration(host, run);
        return;
    }
    await executeImageBatch(host, run);
}

type CanvasImageRetryInput = {
    node: CanvasNodeData;
    retryTargetId: string;
    retryBatchRootId?: string;
    retryMirrorsRoot: boolean;
    retryImageTaskId: string;
    retryStartedAt: number;
    generationConfig: AiConfig;
    retryWorkflow: boolean;
    requestPrompt: string;
    rawPrompt: string;
    panoramaFinalPrompt?: string;
    specExtras?: GenerationSpecExtras;
    isPanorama: boolean;
    useReferenceImages: boolean;
    retryImages: ReferenceImage[];
    retryMask?: ReferenceImage;
    generationType?: CanvasImageGenerationType;
    savedImageMetadata?: CanvasNodeMetadata;
    useCurrentImageInputs: boolean;
};

export async function executeImageRetry(host: CanvasGenerationHost, input: CanvasImageRetryInput) {
    const generation = generationFromConfig(input.generationConfig, Date.now() - input.retryStartedAt);
    const retryContentImages = input.retryImages.filter((item) => item.role !== "mask");
    const retryMask =
        input.retryMask
        ?? input.retryImages.find((item) => item.role === "mask")
        ?? (input.savedImageMetadata ? (await resolveMetadataMask(input.savedImageMetadata)) || undefined : undefined);
    const task = await host.submitNodeTask(input.retryTargetId, input.retryImageTaskId, async (signal, onServerTask) => input.retryWorkflow
        ? await workflowImageTask(await submitCanvasWorkflowTask(input.generationConfig, "image", input.requestPrompt, input.useReferenceImages ? retryContentImages : [], [], [], input.retryTargetId, host.projectId, input.retryImageTaskId, () => onServerTask("workflow"), signal), generation)
        : await createCanvasImageTask({ ...input.generationConfig, quality: input.isPanorama && input.generationConfig.quality === "auto" ? "medium" : input.generationConfig.quality }, input.requestPrompt, input.useReferenceImages ? retryContentImages : [], { signal, onServerTask, nodeId: input.node.id, sourceId: host.projectId, clientTaskId: input.retryImageTaskId, generation, ...(retryMask ? { mask: retryMask } : {}) }));
    if (!host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId)) return;
    const savedMaskUrl = readMetadataMaskUrl(input.savedImageMetadata);
    const workflowFieldValues =
        input.generationConfig.workflowFieldValues &&
        typeof input.generationConfig.workflowFieldValues === "object" &&
        !Array.isArray(input.generationConfig.workflowFieldValues) &&
        Object.keys(input.generationConfig.workflowFieldValues).length > 0
            ? { ...input.generationConfig.workflowFieldValues }
            : undefined;
    const generationMetadata = input.generationType && input.savedImageMetadata
        ? ({
              generationType: input.generationType,
              model: input.generationConfig.model,
              channelId: input.generationConfig.imageChannelId || input.generationConfig.activeChannelId,
              size: input.generationConfig.size,
              quality: input.generationConfig.quality,
              count: input.savedImageMetadata.count || 1,
              references: input.savedImageMetadata.references,
              ...(savedMaskUrl ? { mask: savedMaskUrl } : {}),
              ...(workflowFieldValues ? { workflowFieldValues } : {}),
          } as CanvasNodeMetadata)
        : buildImageGenerationMetadata(
              input.useReferenceImages ? "edit" : "generation",
              input.generationConfig,
              input.useCurrentImageInputs ? input.savedImageMetadata?.count || 1 : 1,
              retryContentImages,
              retryMask,
          );
    const contractMetadata = input.isPanorama
        ? {}
        : metadataFromConfig("image", input.rawPrompt, input.generationConfig, input.specExtras);
    const buildRetryTargetMetadata = (item: CanvasNodeData, taskId: string, startedAt: number): CanvasNodeMetadata => ({
        ...item.metadata,
        ...contractMetadata,
        ...(isPanoramaNodeType(item.type)
            ? {
                  composerContent: item.metadata?.panoramaSourcePrompt || canvasNodePrompt(item) || input.rawPrompt,
                  panoramaSourcePrompt: item.metadata?.panoramaSourcePrompt || canvasNodePrompt(item) || input.rawPrompt,
                  panoramaFinalPrompt: input.panoramaFinalPrompt || input.requestPrompt,
                  panoramaProjection: undefined,
              }
            : {
                  prompt: input.rawPrompt,
                  composerContent: input.rawPrompt,
              }),
        ...generationMetadata,
        taskId,
        startedAt,
        errorDetails: undefined,
    });
    const hasResult = input.retryWorkflow || canvasTaskHasMedia(task, "image");
    if (!hasResult) {
        if (typeof task.progress === "number") {
            const mirrorRootId = input.retryMirrorsRoot ? input.retryBatchRootId : undefined;
            setCanvasNodeTaskProgressWithMirror(host.projectId, input.retryTargetId, task.progress, mirrorRootId);
        }
        host.setNodes((prev) => {
            if (!host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId)) return prev;
            return prev.map((item) => item.id === input.retryBatchRootId && item.metadata?.primaryImageId === input.retryTargetId && item.metadata.taskId === input.retryImageTaskId
                ? { ...item, metadata: { ...item.metadata, taskId: task.id } }
                : item.id === input.retryTargetId ? {
                ...item,
                type: isPanoramaNodeType(item.type) ? CanvasNodeType.Panorama : CanvasNodeType.Image,
                metadata: buildRetryTargetMetadata(item, task.id, parseCanvasTaskTime(task.startedAt ?? task.createdAt) || input.retryStartedAt),
            } : item);
        });
        return;
    }
    await applyGenerationTaskResultToNodes({
        runtime: host.generationRuntime,
        nodeId: input.retryTargetId,
        canvasId: host.projectId,
        task,
        kind: "image",
        generation: withGenerationDuration(generation, Date.now() - input.retryStartedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) => {
            if (!host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId)) return nodes;
            let next = nodes.map((item) => item.id === input.retryTargetId ? {
                ...item,
                type: isPanoramaNodeType(item.type) ? CanvasNodeType.Panorama : CanvasNodeType.Image,
                metadata: buildRetryTargetMetadata(item, ready.id, parseCanvasTaskTime(ready.startedAt ?? ready.createdAt) || input.retryStartedAt),
            } : item);
            const previousMedia = host.nodeTaskRunsRef.current.get(input.retryTargetId)?.previousMedia;
            next = applyCanvasImageTaskUpdate(next, input.retryTargetId, ready, input.retryStartedAt, { width: input.node.width, height: input.node.height }, input.retryImageTaskId, previousMedia, host.projectId);
            if (input.retryMirrorsRoot && input.retryBatchRootId && ready.source !== "workflow" && canvasTaskHasMedia(ready, "image")) {
                next = applyCanvasImageTaskUpdate(next, input.retryBatchRootId, ready, input.retryStartedAt, { width: input.node.width, height: input.node.height }, undefined, previousMedia, host.projectId);
            }
            return next;
        },
        commitConnections: (connections, ready) => host.isNodeTaskActive(input.retryTargetId, input.retryImageTaskId) ? applyCanvasImageTaskConnections(connections, input.retryTargetId, ready, input.retryBatchRootId) : connections,
    });
}
