import { nanoid } from "nanoid";

import { buildLightingLabel, type CanvasImageLightingOptions } from "@/features/canvas/lib/canvas-image-lighting";
import { missingNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { createCanvasImageTask } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { buildGenerationConfig } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost } from "./canvas-generation-executor-types";
import { NODE_STATUS_ERROR, NODE_STATUS_LOADING, buildImageGenerationMetadata, commitImageResult } from "./canvas-image-generation-shared";

/** AI 打光生成：与多角度生成共用同一套图片任务提交、计费与落盘主链路。 */
export async function executeImageLighting(
    host: CanvasGenerationHost,
    node: CanvasNodeData,
    options: CanvasImageLightingOptions,
    prompt: string,
) {
    if (!node.metadata?.content) return;
    const specError = missingNodeGenerationSpec(node);
    if (specError) {
        host.message.error(specError);
        return;
    }
    const generationConfig = { ...buildGenerationConfig(host.effectiveConfig, node, "image"), count: "1" };
    if (!host.isAiConfigReady(generationConfig, generationConfig.model)) {
        host.openConfigDialog(true);
        return;
    }
    const childId = nanoid();
    const imageConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Image];
    const title = buildLightingLabel(options);
    const trimmedPrompt = prompt.trim();
    if (!trimmedPrompt) return;
    const referenceImages = [{
        id: node.id,
        name: `image-${node.id}.png`,
        type: node.metadata.mimeType || "image/png",
        dataUrl: node.metadata.content,
        storageKey: node.metadata.storageKey,
    }];
    const generationMetadata = buildImageGenerationMetadata("edit", generationConfig, 1, referenceImages);
    const clientTaskId = `client_image_task_${nanoid()}`;
    const startedAt = Date.now();
    host.setLightingNodeId(null);
    const runningRequest = host.generationRuntime.begin(`${host.projectId}:${childId}`).version;
    host.runningRequestRef.current = runningRequest;
    host.setRunningNodeId(childId);
    host.setNodes((prev) => [
        ...prev,
        {
            id: childId,
            type: CanvasNodeType.Image,
            title,
            position: { x: node.position.x + node.width + 96, y: node.position.y },
            width: imageConfig.width,
            height: imageConfig.height,
            metadata: { prompt: trimmedPrompt, status: NODE_STATUS_LOADING, clientTaskId, taskId: clientTaskId, startedAt, ...generationMetadata },
        },
    ]);
    host.setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
    host.setSelectedNodeIds(new Set([childId]));
    host.setDialogNodeId(childId);
    try {
        const generation = generationFromConfig(generationConfig);
        const task = await host.submitNodeTask(childId, clientTaskId, (signal, onServerTask) =>
            createCanvasImageTask(generationConfig, trimmedPrompt, referenceImages, {
                signal,
                onServerTask,
                nodeId: childId,
                sourceId: host.projectId,
                clientTaskId,
                generation,
            }),
        );
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        await commitImageResult(host, {
            nodeId: childId,
            task,
            startedAt,
            generation,
            fallbackSize: { width: imageConfig.width, height: imageConfig.height },
            clientTaskId,
            active: () => host.isNodeTaskActive(childId, clientTaskId),
            connect: true,
        });
    } catch (error) {
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        const errorDetails = error instanceof Error ? error.message : "生成失败";
        host.setNodes((prev) => prev.map((item) => (item.id === childId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item)));
    } finally {
        if (host.runningRequestRef.current === runningRequest) host.setRunningNodeId(null);
    }
}
