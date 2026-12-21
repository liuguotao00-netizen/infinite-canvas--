
import { sanitizeAssetGenerationInfo } from "@/shared/lib/asset-generation";
import { readImageMeta } from "@/shared/lib/image-utils";
import { requestBlob } from "@/shared/api/client";
import { getMediaBlob, resolveMediaUrl, setMediaBlob } from "@/shared/media/file-storage";
import { type MaterializeGenerationTaskOutput } from "./generation-task-materializer";
import { generationTaskMedia, mediaItemForOutput, throwIfAborted } from "./generation-task-asset-helpers";



import { type GenerationMediaRef } from "@/shared/api/generation-task/generation-task-types";
import type { NewAsset } from "@/shared/types/asset";
import { getImageBlob, resolveImageUrl, setImageBlob } from "@/shared/media/image-storage";
import { generationArtifactStorageKey, loadOrStoreGenerationArtifact } from "./generation-artifact-sink";

import { getCachedResourceBlob } from "@/shared/media/resource-blob-cache";



import { generationAssetTitle } from "@/features/canvas/lib/generation-asset-title";



/** 生成任务输出物化成素材：图片/视频/音频产物分别存储并构造统一 NewAsset，不依赖工厂闭包状态。 */
async function storedGenerationImage(result: GenerationMediaRef, effectKey: string, scope: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    if (result.storageKey) {
        void getCachedResourceBlob(result.storageKey).catch(() => undefined);
        const url = await resolveImageUrl(result.storageKey, result.dataUrl);
        if (!url) throw new Error("图片结果资源不可用");
        const meta = result.width && result.height ? undefined : await readImageMeta(url);
        throwIfAborted(signal);
        return {
            url,
            storageKey: result.storageKey,
            width: result.width || meta?.width || 1024,
            height: result.height || meta?.height || 1024,
            bytes: result.bytes || 0,
            mimeType: result.mimeType || "image/png",
        };
    }
    if (!result.dataUrl) throw new Error("生成任务缺少图片输出");
    const storageKey = generationArtifactStorageKey(effectKey, "image", scope);
    const blob = await loadOrStoreGenerationArtifact({
        effectKey: storageKey,
        read: (key) => getImageBlob(key),
        materialize: async () => requestBlob(result.dataUrl!, { signal }),
        write: async (key, artifact) => {
            await setImageBlob(key, artifact);
        },
    });
    throwIfAborted(signal);
    const url = await resolveImageUrl(storageKey);
    throwIfAborted(signal);
    if (!url) throw new Error("图片结果资源不可用");
    const meta = result.width && result.height ? undefined : await readImageMeta(url);
    throwIfAborted(signal);
    return {
        url,
        storageKey,
        width: result.width || meta?.width || 1024,
        height: result.height || meta?.height || 1024,
        bytes: result.bytes || blob.size,
        mimeType: result.mimeType || blob.type || "image/png",
    };
}

async function storedGenerationMedia(
    dataUrl: string,
    effectKey: string,
    mediaType: "video" | "audio",
    metadata: { width?: number; height?: number; durationMs?: number; bytes?: number; mimeType: string },
    scope: string,
    signal?: AbortSignal,
) {
    throwIfAborted(signal);
    const storageKey = generationArtifactStorageKey(effectKey, mediaType, scope);
    const blob = await loadOrStoreGenerationArtifact({
        effectKey: storageKey,
        read: (key) => getMediaBlob(key),
        materialize: async () => requestBlob(dataUrl, { signal }),
        write: async (key, artifact) => {
            await setMediaBlob(key, artifact);
        },
    });
    throwIfAborted(signal);
    const url = await resolveMediaUrl(storageKey);
    throwIfAborted(signal);
    if (!url) throw new Error(`${mediaType === "video" ? "视频" : "音频"}结果资源不可用`);
    return {
        url,
        storageKey,
        width: metadata.width,
        height: metadata.height,
        durationMs: metadata.durationMs,
        bytes: metadata.bytes || blob.size,
        mimeType: metadata.mimeType || blob.type,
    };
}

async function cachedRemoteGenerationVideo(video: GenerationMediaRef, signal?: AbortSignal) {
    if (!video.storageKey) throw new Error("生成视频缺少云端资源标识");
    throwIfAborted(signal);
    void getCachedResourceBlob(video.storageKey).catch(() => undefined);
    const url = await resolveMediaUrl(video.storageKey, video.dataUrl);
    throwIfAborted(signal);
    if (!url) throw new Error("生成视频资源地址为空，未标记为成功");
    return {
        url,
        storageKey: video.storageKey,
        width: video.width || 0,
        height: video.height || 0,
        durationMs: video.durationMs,
        bytes: video.bytes || 0,
        mimeType: video.mimeType || "video/mp4",
    };
}

export async function generationOutputAsset(input: Parameters<MaterializeGenerationTaskOutput>[0], scope: string): Promise<NewAsset> {
    throwIfAborted(input.signal);
    const media = generationTaskMedia(input.task);
    const item = mediaItemForOutput(media, input.output);
    const title = generationAssetTitle(input.task, input.output.mediaType === "video" ? "video" : input.output.mediaType === "audio" ? "audio" : "image", input.output.outputIndex, input.task.outputs?.length || media.length || 1);
    const metadata = {
        source: "generation-task",
        generationEffectKey: input.effectKey,
        taskId: input.task.id,
        outputIndex: input.output.outputIndex,
        prompt: input.task.prompt,
        conversationId: input.task.clientContext?.conversationId,
        messageId: input.task.clientContext?.messageId,
        batchIndex: input.task.clientContext?.batchIndex,
    };
    const generation = sanitizeAssetGenerationInfo(input.task.generation);

    if (input.output.mediaType === "image" || !input.output.mediaType) {
        if (!item) throw new Error("生成任务缺少图片输出");
        const stored = await storedGenerationImage(item, input.effectKey, scope, input.signal);
        return {
            kind: "image",
            title,
            category: "material",
            coverUrl: stored.url,
            tags: ["生成"],
            status: "confirmed",
            source: "生成任务",
            ...(generation ? { generation } : {}),
            metadata,
            data: {
                dataUrl: stored.url,
                storageKey: stored.storageKey,
                width: stored.width,
                height: stored.height,
                bytes: stored.bytes,
                mimeType: stored.mimeType,
            },
        };
    }

    if (input.output.mediaType === "video") {
        if (!item) throw new Error("生成任务缺少视频输出");
        const stored = item.storageKey
            ? await cachedRemoteGenerationVideo(item, input.signal)
            : await storedGenerationMedia(
                  item.dataUrl || "",
                  input.effectKey,
                  "video",
                  {
                      width: item.width,
                      height: item.height,
                      durationMs: item.durationMs,
                      bytes: item.bytes,
                      mimeType: item.mimeType || "video/mp4",
                  },
                  scope,
                  input.signal,
              );
        if (!stored.url) throw new Error("视频结果资源不可用");
        return {
            kind: "video",
            title,
            category: "material",
            coverUrl: "",
            tags: ["生成"],
            status: "confirmed",
            source: "生成任务",
            ...(generation ? { generation } : {}),
            metadata,
            data: {
                url: stored.url,
                storageKey: stored.storageKey,
                width: stored.width || 0,
                height: stored.height || 0,
                durationMs: stored.durationMs,
                bytes: stored.bytes,
                mimeType: stored.mimeType || "video/mp4",
            },
        };
    }

    if (!item) throw new Error("生成任务缺少音频输出");
    const stored = item.storageKey
        ? {
              url: await resolveMediaUrl(item.storageKey, item.dataUrl),
              storageKey: item.storageKey,
              durationMs: item.durationMs,
              bytes: item.bytes || 0,
              mimeType: item.mimeType || "audio/mpeg",
          }
        : await storedGenerationMedia(
              item.dataUrl || "",
              input.effectKey,
              "audio",
              {
                  durationMs: item.durationMs,
                  bytes: item.bytes,
                  mimeType: item.mimeType || "audio/mpeg",
              },
              scope,
              input.signal,
          );
    if (!stored.url) throw new Error("音频结果资源不可用");
    return {
        kind: "audio",
        title,
        category: "material",
        coverUrl: "",
        tags: ["生成"],
        status: "confirmed",
        source: "生成任务",
        ...(generation ? { generation } : {}),
        metadata,
        data: {
            url: stored.url,
            storageKey: stored.storageKey,
            durationMs: stored.durationMs,
            bytes: stored.bytes,
            mimeType: stored.mimeType || "audio/mpeg",
        },
    };
}
