import { nanoid } from "nanoid";

import { missingNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { IMAGE_MASK_EDIT_PROMPT_PREFIX } from "@/shared/lib/image-reference-prompt";
import { createCanvasImageTask } from "@/shared/runtime-bridge";

import type { CanvasImageMaskEditPayload } from "@/shared/components/workbench/canvas-node-mask-edit-dialog";
import type { CanvasImageAngleParams } from "./components/canvas-node-angle-dialog";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { buildGenerationConfig } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost } from "./canvas-generation-executor-types";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { NODE_STATUS_ERROR, NODE_STATUS_LOADING, buildAngleLabel, buildImageGenerationMetadata, commitImageResult } from "./canvas-image-generation-shared";

/** 局部重绘与多角度生成：复用统一图片任务提交与结果落盘逻辑。 */
export async function executeImageMaskEdit(host: CanvasGenerationHost, node: CanvasNodeData, payload: CanvasImageMaskEditPayload) {
    if (!node.metadata?.content) return;
    const specError = missingNodeGenerationSpec(node);
    if (specError) {
        host.message.error(specError);
        return;
    }
    const baseGenerationConfig = buildGenerationConfig(host.effectiveConfig, node, "image");
    const generationConfig = { ...baseGenerationConfig, model: payload.model || baseGenerationConfig.model, activeChannelId: payload.channelId || baseGenerationConfig.imageChannelId || baseGenerationConfig.activeChannelId, imageChannelId: payload.channelId || baseGenerationConfig.imageChannelId, count: "1" };
    if (!host.isAiConfigReady(generationConfig, generationConfig.model)) {
        host.openConfigDialog(true);
        return;
    }
    const userPrompt = payload.prompt.trim();
    const prompt = `${IMAGE_MASK_EDIT_PROMPT_PREFIX}${userPrompt}`;
    const childId = nanoid();
    const clientTaskId = `client_image_task_${nanoid()}`;
    const markedReference = { id: `${node.id}-marked`, name: `image-${node.id}-marked.png`, type: "image/png", dataUrl: payload.markedDataUrl };
    const generationMetadata = buildImageGenerationMetadata("edit", generationConfig, 1, [markedReference]);
    const childNode: CanvasNodeData = {
        id: childId,
        type: CanvasNodeType.Image,
        title: userPrompt.slice(0, 32) || "局部编辑结果",
        position: { x: node.position.x + node.width + 96, y: node.position.y },
        width: node.width,
        height: node.height,
        metadata: { prompt, status: NODE_STATUS_LOADING, startedAt: Date.now(), clientTaskId, taskId: clientTaskId, ...generationMetadata },
    };
    host.setMaskEditNodeId(null);
    const runningRequest = host.generationRuntime.begin(`${host.projectId}:${childId}`).version;
    host.runningRequestRef.current = runningRequest;
    host.setRunningNodeId(childId);
    host.setNodes((prev) => [...prev, childNode]);
    host.setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
    host.setSelectedNodeIds(new Set([childId]));
    host.setSelectedConnectionId(null);
    host.setDialogNodeId(childId);
    try {
        const generation = generationFromConfig(generationConfig);
        const task = await host.submitNodeTask(childId, clientTaskId, (signal, onServerTask) => createCanvasImageTask(generationConfig, prompt, [markedReference], { signal, onServerTask, nodeId: childId, sourceId: host.projectId, clientTaskId, generation }));
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        await commitImageResult(host, {
            nodeId: childId,
            task,
            startedAt: childNode.metadata?.startedAt || Date.now(),
            generation,
            fallbackSize: { width: node.width, height: node.height },
            clientTaskId,
            active: () => host.isNodeTaskActive(childId, clientTaskId),
            connect: true,
        });
    } catch (error) {
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        const errorDetails = error instanceof Error ? error.message : "局部修改失败";
        host.message.error(errorDetails);
        host.setNodes((prev) => prev.map((item) => (item.id === childId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item)));
    } finally {
        if (host.runningRequestRef.current === runningRequest) host.setRunningNodeId(null);
    }
}

export async function executeImageAngle(host: CanvasGenerationHost, node: CanvasNodeData, params: CanvasImageAngleParams) {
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
    const title = buildAngleLabel(params);
    const prompt = `基于参考图重新生成同一主体的新视角，保持主体、颜色、材质和画面风格一致，不要只做透视变形。${title}。`;
    const referenceImages = [{ id: node.id, name: `image-${node.id}.png`, type: node.metadata.mimeType || "image/png", dataUrl: node.metadata.content, storageKey: node.metadata.storageKey }];
    const generationMetadata = buildImageGenerationMetadata("edit", generationConfig, 1, referenceImages);
    const clientTaskId = `client_image_task_${nanoid()}`;
    const startedAt = Date.now();
    host.setAngleNodeId(null);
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
            metadata: { prompt, status: NODE_STATUS_LOADING, clientTaskId, taskId: clientTaskId, startedAt, ...generationMetadata },
        },
    ]);
    host.setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
    host.setSelectedNodeIds(new Set([childId]));
    host.setDialogNodeId(childId);
    try {
        const generation = generationFromConfig(generationConfig);
        const task = await host.submitNodeTask(childId, clientTaskId, (signal, onServerTask) => createCanvasImageTask(generationConfig, prompt, referenceImages, { signal, onServerTask, nodeId: childId, sourceId: host.projectId, clientTaskId, generation }));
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
