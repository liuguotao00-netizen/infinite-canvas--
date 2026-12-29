import { nanoid } from "nanoid";

import type { CanvasImageTask } from "@/shared/api/image";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { missingNodeGenerationSpec } from "@/features/canvas/lib/generation-contract";
import { imageExecutionCapabilities } from "@/features/canvas/lib/model-capability-resolution";
import { generationFromConfig } from "@/shared/lib/asset-generation";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { deleteStoredImages, uploadImage } from "@/shared/media/image-storage";
import { createCanvasImageTask, pollCanvasImageTaskStatus } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData, type CanvasPortraitEmotionEdit } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import {
    emotionGenerationAspectRatio,
    type PortraitEmotionEditRegion,
    type PortraitEmotionPayload,
    type PortraitFaceBox,
} from "../media/domain/portrait-emotion";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { buildGenerationConfig, canvasTaskHasMedia, canvasTaskMediaURL } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost } from "./canvas-generation-executor-types";
import {
    NODE_STATUS_ERROR,
    NODE_STATUS_LOADING,
    buildImageGenerationMetadata,
    commitImageResult,
    persistGeneratedImageReferences,
} from "./canvas-image-generation-shared";

export type CompositeEmotionPort = (
    sourceUrl: string,
    generatedUrl: string,
    region: PortraitEmotionEditRegion,
    faceBox: PortraitFaceBox,
    signal?: AbortSignal,
) => Promise<Blob>;

const POLL_INTERVAL_MS = 1500;
const MAX_POLL_DURATION_MS = 5 * 60 * 1000;

function proxySafeMediaUrl(url?: string, storageKey?: string): string {
    const resourceId = resourceIdFromStorageKey(storageKey);
    if (resourceId) return resourceFileUrl(resourceId, undefined, { proxy: true });
    return (url || "").trim();
}

function resolveEmotionProviderSize(config: ReturnType<typeof buildGenerationConfig>, region: PortraitEmotionEditRegion): string {
    const profile = catalogImageProfile(config, config.model, config.imageChannelId);
    const preferredRatio = emotionGenerationAspectRatio(region);
    if (!profile || profile.size.parameter === "none") return config.size;
    if (profile.size.values.includes(preferredRatio) || profile.size.allowCustom) return preferredRatio;
    return config.size || profile.size.default || profile.size.values[0] || "1:1";
}

function sleepWithAbort(ms: number, signal?: AbortSignal): Promise<void> {
    return new Promise((resolve, reject) => {
        if (signal?.aborted) {
            reject(new DOMException("已取消", "AbortError"));
            return;
        }
        const timer = window.setTimeout(() => {
            signal?.removeEventListener("abort", onAbort);
            resolve();
        }, ms);
        const onAbort = () => {
            window.clearTimeout(timer);
            reject(new DOMException("已取消", "AbortError"));
        };
        signal?.addEventListener("abort", onAbort, { once: true });
    });
}

/**
 * 将模型生成的局部裁切重绘图按边缘 RGB 增益校准 + 羽化椭圆像素融合回原图并上传，
 * 返回携带融合后成品的 `CanvasImageTask` 供统一节点落盘流程消费。
 */
export async function compositeEmotionTaskResult(input: {
    sourceNode: CanvasNodeData | undefined;
    emotionEdit: CanvasPortraitEmotionEdit;
    task: CanvasImageTask;
    compositeEmotion: CompositeEmotionPort;
    signal?: AbortSignal;
}): Promise<CanvasImageTask> {
    const { sourceNode, emotionEdit, task, compositeEmotion, signal } = input;
    const sourceUrl = proxySafeMediaUrl(sourceNode?.metadata?.content, sourceNode?.metadata?.storageKey);
    if (!sourceUrl) return task;
    const generatedStorageKey =
        task.storageKey || task.imageStorage?.[0]?.storageKey || task.outputs?.[0]?.providerArtifactRef;
    const generatedUrl = proxySafeMediaUrl(canvasTaskMediaURL(task) || task.url, generatedStorageKey);
    if (!generatedUrl) return task;
    const compositedBlob = await compositeEmotion(
        sourceUrl,
        generatedUrl,
        emotionEdit.editRegion,
        emotionEdit.faceBox,
        signal,
    );
    signal?.throwIfAborted();
    const uploaded = await uploadImage(compositedBlob);
    const compositedOutput = {
        outputIndex: 0,
        mediaType: "image" as const,
        storageKey: uploaded.storageKey,
        providerArtifactRef: uploaded.storageKey,
        mimeType: uploaded.mimeType,
        bytes: uploaded.bytes,
        width: uploaded.width,
        height: uploaded.height,
        url: uploaded.url,
    };
    return {
        ...task,
        url: uploaded.url,
        storageKey: uploaded.storageKey,
        mimeType: uploaded.mimeType,
        bytes: uploaded.bytes,
        width: uploaded.width,
        height: uploaded.height,
        outputs: [compositedOutput],
        imageStorage: [uploaded],
        resultJson: JSON.stringify({
            media: [
                {
                    url: uploaded.url,
                    storageKey: uploaded.storageKey,
                    mimeType: uploaded.mimeType,
                    bytes: uploaded.bytes,
                    width: uploaded.width,
                    height: uploaded.height,
                    mediaType: "image",
                },
            ],
        }),
    };
}

/**
 * 表情精调生成执行器（局部裁切 + 人物参考 + 可选蒙版 → 模型局部重绘 → 边缘色彩校准与羽化椭圆像素融合回原图）。
 */
export async function executeImageEmotion(
    host: CanvasGenerationHost,
    node: CanvasNodeData,
    payload: PortraitEmotionPayload,
    compositeEmotion?: CompositeEmotionPort,
) {
    if (!node.metadata?.content && !node.metadata?.storageKey) return;
    const specError = missingNodeGenerationSpec(node);
    if (specError) {
        host.message.error(specError);
        return;
    }
    const baseConfig = buildGenerationConfig(host.effectiveConfig, node, "image");
    const providerSize = resolveEmotionProviderSize(baseConfig, payload.editRegion);
    const generationConfig = {
        ...baseConfig,
        count: "1",
        size: providerSize,
        quality: !baseConfig.quality || baseConfig.quality === "auto" ? "high" : baseConfig.quality,
    };
    if (!host.isAiConfigReady(generationConfig, generationConfig.model)) {
        host.openConfigDialog(true);
        return;
    }
    const capabilities = imageExecutionCapabilities(generationConfig, generationConfig.model, generationConfig.imageChannelId);
    if (capabilities.available && !capabilities.acceptsReferenceImages) {
        host.message.error("当前图片模型不支持参考图输入，无法执行表情局部精调");
        return;
    }

    const rawReferences: ReferenceImage[] = [
        {
            id: `${node.id}-${payload.presetId}-edit-region`,
            name: "emotion-edit-region.png",
            type: "image/png",
            dataUrl: payload.sourceDataUrl,
        },
        {
            id: `${node.id}-${payload.presetId}-character`,
            name: `${payload.characterName}-face.jpg`,
            type: "image/jpeg",
            dataUrl: payload.characterDataUrl,
        },
    ];
    const rawMask: ReferenceImage | undefined = capabilities.supportsMask
        ? {
              id: `${node.id}-${payload.presetId}-mask`,
              name: "emotion-mask.png",
              type: "image/png",
              dataUrl: payload.maskDataUrl,
              role: "mask",
          }
        : undefined;

    const childId = nanoid();
    const imageConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Image];
    const title = `${payload.characterName} · ${payload.label}`;
    const trimmedPrompt = payload.prompt.trim();
    if (!trimmedPrompt) return;

    const emotionEdit: CanvasPortraitEmotionEdit = {
        sourceNodeId: node.id,
        characterName: payload.characterName,
        presetId: payload.presetId,
        intimacy: payload.intimacy,
        arousal: payload.arousal,
        label: payload.label,
        faceBox: {
            id: payload.faceBox.id,
            x: payload.faceBox.x,
            y: payload.faceBox.y,
            width: payload.faceBox.width,
            height: payload.faceBox.height,
            source: payload.faceBox.source,
        },
        editRegion: payload.editRegion,
        sourceWidth: payload.imageWidth,
        sourceHeight: payload.imageHeight,
    };

    const sourceRef: ReferenceImage = {
        id: node.id,
        name: `image-${node.id}.png`,
        type: node.metadata?.mimeType || "image/png",
        dataUrl: node.metadata?.content || "",
        storageKey: node.metadata?.storageKey,
    };
    const generationMetadata = {
        ...buildImageGenerationMetadata("edit", generationConfig, 1, [sourceRef]),
        size: `${payload.imageWidth}x${payload.imageHeight}`,
    };
    const clientTaskId = `client_image_task_${nanoid()}`;
    const startedAt = Date.now();

    host.setEmotionNodeId?.(null);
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
            width: node.width || imageConfig.width,
            height: node.height || imageConfig.height,
            metadata: {
                prompt: trimmedPrompt,
                status: NODE_STATUS_LOADING,
                clientTaskId,
                taskId: clientTaskId,
                startedAt,
                ...generationMetadata,
                portraitEmotionEdit: emotionEdit,
            },
        },
    ]);
    host.setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
    host.setSelectedNodeIds(new Set([childId]));
    host.setSelectedConnectionId(null);
    host.setDialogNodeId(childId);

    let uploadedTempKeys: string[] = [];
    try {
        const generation = generationFromConfig(generationConfig);
        const task = await host.submitNodeTask(childId, clientTaskId, async (signal, onServerTask) => {
            const persisted = await persistGeneratedImageReferences(rawReferences, rawMask, signal);
            uploadedTempKeys = persisted.uploadedKeys;
            const created = await createCanvasImageTask(generationConfig, trimmedPrompt, persisted.references, {
                signal,
                onServerTask,
                nodeId: childId,
                sourceId: host.projectId,
                clientTaskId,
                generation,
                ...(persisted.mask ? { mask: persisted.mask } : {}),
            });
            // 将服务端 taskId 立即写入节点，确保用户中途刷新也能由轮询器恢复并自动走局部融合。
            if (created.id && created.id !== clientTaskId) {
                host.setNodes((prev) =>
                    prev.map((item) =>
                        item.id === childId && item.metadata?.clientTaskId === clientTaskId
                            ? { ...item, metadata: { ...item.metadata, taskId: created.id } }
                            : item,
                    ),
                );
            }
            let current = created;
            const pollDeadline = Date.now() + MAX_POLL_DURATION_MS;
            while (
                !canvasTaskHasMedia(current, "image") &&
                !generationTaskCompletedStatus(current.status) &&
                !generationTaskFailedStatus(current.status) &&
                !generationTaskStoppedStatus(current.status) &&
                Date.now() < pollDeadline
            ) {
                await sleepWithAbort(POLL_INTERVAL_MS, signal);
                current = await pollCanvasImageTaskStatus(created.id, signal, generation);
            }
            if (
                compositeEmotion &&
                canvasTaskHasMedia(current, "image") &&
                !generationTaskFailedStatus(current.status) &&
                !generationTaskStoppedStatus(current.status)
            ) {
                const liveSource = host.nodesRef.current.find((item) => item.id === node.id) ?? node;
                return await compositeEmotionTaskResult({
                    sourceNode: liveSource,
                    emotionEdit,
                    task: current,
                    compositeEmotion,
                    signal,
                });
            }
            return current;
        });
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        await commitImageResult(host, {
            nodeId: childId,
            task,
            startedAt,
            generation,
            fallbackSize: { width: node.width || imageConfig.width, height: node.height || imageConfig.height },
            clientTaskId,
            active: () => host.isNodeTaskActive(childId, clientTaskId),
            connect: true,
        });
    } catch (error) {
        if (!host.isNodeTaskActive(childId, clientTaskId)) return;
        const errorDetails = error instanceof Error ? error.message : "表情精调生成失败";
        host.message.error(errorDetails);
        host.setNodes((prev) =>
            prev.map((item) =>
                item.id === childId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item,
            ),
        );
    } finally {
        if (uploadedTempKeys.length) {
            void deleteStoredImages(uploadedTempKeys).catch(() => undefined);
        }
        if (host.runningRequestRef.current === runningRequest) host.setRunningNodeId(null);
    }
}
