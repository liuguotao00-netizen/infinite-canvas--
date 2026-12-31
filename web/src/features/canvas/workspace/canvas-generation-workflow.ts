import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/shared/lib/asset-generation";


import { workflowProviderFromProtocol } from "@/shared/lib/model-channel";

import {
    buildWorkflowFieldValuesPayload,
    comfyOutputStorageKey,
    getCustomExposedWorkflowFields,
    submitWorkflowTask,
    workflowMediaSource,
    type WorkflowGenerationTask,
} from "@/shared/api/workflow-generation";
import type { CanvasAudioTask } from "@/shared/api/audio";
import { generationMediaItem, stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task-media";

import type { CanvasImageTask } from "@/shared/api/image";
import type { VideoResponse } from "@/shared/api/video";
import { materializeImageOutputs } from "@/shared/runtime-bridge";

import { downloadRemoteMedia, uploadMediaFile } from "@/shared/media/file-storage";

import { catalogModelCostFor, catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";



















/** 画布工作流任务桥接：提交工作流任务并把工作流结果转换为统一图片/视频/音频任务结构。 */
export async function submitCanvasWorkflowTask(config: AiConfig, mode: "image" | "video" | "audio", prompt: string, images: ReferenceImage[], videos: ReferenceVideo[], audios: ReferenceAudio[], nodeId: string, projectId: string, clientTaskId: string, onServerTask?: () => void, signal?: AbortSignal) {
    const accountId = useUserStore.getState().user?.id ?? "";
    if (!accountId) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const channelId = channelIdForActiveModel(config);
    const modelKey = config.model.trim();
    const provider = workflowProviderFromProtocol(catalogModelProtocol(config, modelKey, channelId));
    const mediaProvider = provider === "comfyui" || provider === "runninghub" ? provider : undefined;
    const customFields = getCustomExposedWorkflowFields(catalogModelCostFor(config, modelKey, channelId)?.capabilityConfig);
    const fieldValues = buildWorkflowFieldValuesPayload(customFields, config.workflowFieldValues);
    const [referenceImages, referenceVideos, referenceAudios] = await Promise.all([
        Promise.all(images.map((image) => workflowMediaSource(image.dataUrl, mediaProvider))),
        Promise.all(videos.map((video) => workflowMediaSource(video.url, mediaProvider))),
        Promise.all(audios.map((audio) => workflowMediaSource(audio.url, mediaProvider))),
    ]);
    if ((useUserStore.getState().user?.id ?? "") !== accountId) throw new Error("登录状态已变化");
    signal?.throwIfAborted();
    onServerTask?.();
    const task = await submitWorkflowTask({
        channelId,
        modelKey,
        config,
        surface: "canvas",
        expectedCapability: mode,
        prompt,
        systemPrompt: config.systemPrompt,
        fieldValues,
        referenceImages,
        referenceVideos,
        referenceAudios,
        size: config.size,
        quality: config.quality,
        count: mode === "image" ? 1 : undefined,
        videoSeconds: config.videoSeconds,
        vquality: config.vquality,
        videoGenerateAudio: config.videoGenerateAudio === "true",
        videoWatermark: config.videoWatermark === "true",
        audioVoice: config.audioVoice,
        audioFormat: config.audioFormat,
        audioSpeed: Number(config.audioSpeed) || 1,
        audioInstructions: config.audioInstructions,
        source: "canvas", sourceId: projectId, nodeId, clientTaskId,
    });
    if ((useUserStore.getState().user?.id ?? "") !== accountId) throw new Error("登录状态已变化");
    return task;
}

export async function workflowImageTask(task: WorkflowGenerationTask, generation?: AssetGenerationInfo): Promise<CanvasImageTask> {
    const accountId = useUserStore.getState().user?.id ?? "";
    if (!accountId) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const normalizedGeneration = sanitizeAssetGenerationInfo(generation);
    const images = task.status === "succeeded" ? await materializeImageOutputs({
        taskId: task.id,
        ...(normalizedGeneration ? { generation: normalizedGeneration } : {}),
        outputs: (task.urls || []).map((url, outputIndex) => {
            const storageKey = comfyOutputStorageKey(url);
            return { outputIndex, providerArtifactRef: storageKey || undefined, storageKey: storageKey || undefined, url };
        }),
    }) : [];
    if ((useUserStore.getState().user?.id ?? "") !== accountId) throw new Error("登录状态已变化");
    return {
        id: task.id,
        source: "workflow",
        status: task.status === "succeeded" ? "completed" : task.status,
        progress: task.progress,
        url: images[0]?.url,
        imageStorage: images,
        storageKey: images[0]?.storageKey,
        width: images[0]?.width,
        height: images[0]?.height,
        mimeType: images[0]?.mimeType,
        bytes: images[0]?.bytes,
        resultJson: images.length
            ? stringifyGenerationResultJson({ mode: "image", media: images.map((image) => generationMediaItem("image", image)) })
            : undefined,
        outputs: images.map((image, outputIndex) => ({
            outputIndex,
            mediaType: "image" as const,
            providerArtifactRef: image.storageKey,
            materializedAssetId: image.assetId,
        })),
        ...(normalizedGeneration ? { generation: normalizedGeneration } : {}),
        error: task.error ? { message: task.error } : undefined,
    };
}

export async function workflowVideoTask(task: WorkflowGenerationTask): Promise<VideoResponse> {
    const accountId = useUserStore.getState().user?.id ?? "";
    if (!accountId) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const sourceUrl = task.status === "succeeded" ? task.urls?.[0] || "" : "";
    const storageKey = comfyOutputStorageKey(sourceUrl);
    const video = sourceUrl && !storageKey ? await uploadMediaFile(await downloadRemoteMedia(sourceUrl), "workflow-video") : null;
    if ((useUserStore.getState().user?.id ?? "") !== accountId) throw new Error("登录状态已变化");
    const url = video?.url || sourceUrl;
    const key = video?.storageKey || storageKey;
    const media = key || url ? [generationMediaItem("video", { storageKey: key, url })] : [];
    if (url && media[0] && !media[0].dataUrl) media[0] = { ...media[0], dataUrl: url };
    return {
        id: task.id,
        status: task.status === "succeeded" ? "completed" : task.status,
        progress: task.progress,
        url,
        storageKey: key,
        resultJson: media.length ? stringifyGenerationResultJson({ mode: "video", media }) : undefined,
        outputs: key ? [{ outputIndex: 0, mediaType: "video", providerArtifactRef: key }] : undefined,
        error: task.error ? { message: task.error } : undefined,
    };
}

export async function workflowAudioTask(task: WorkflowGenerationTask): Promise<CanvasAudioTask> {
    const accountId = useUserStore.getState().user?.id ?? "";
    if (!accountId) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const sourceUrl = task.status === "succeeded" ? task.urls?.[0] || "" : "";
    const storageKey = comfyOutputStorageKey(sourceUrl);
    const audio = sourceUrl && !storageKey ? await uploadMediaFile(await downloadRemoteMedia(sourceUrl), "workflow-audio") : null;
    if ((useUserStore.getState().user?.id ?? "") !== accountId) throw new Error("登录状态已变化");
    const url = audio?.url || sourceUrl;
    const key = audio?.storageKey || storageKey;
    const media = key || url ? [generationMediaItem("audio", { storageKey: key, url, mimeType: audio?.mimeType || "audio/mpeg", bytes: audio?.bytes || 0 })] : [];
    if (url && media[0] && !media[0].dataUrl) media[0] = { ...media[0], dataUrl: url };
    return {
        id: task.id,
        status: task.status === "succeeded" ? "completed" : task.status,
        progress: task.progress,
        url,
        storageKey: key,
        mimeType: audio?.mimeType || "audio/mpeg",
        bytes: audio?.bytes || 0,
        resultJson: media.length ? stringifyGenerationResultJson({ mode: "audio", media }) : undefined,
        outputs: key ? [{ outputIndex: 0, mediaType: "audio", providerArtifactRef: key }] : undefined,
        error: task.error ? { message: task.error } : undefined,
    };
}
