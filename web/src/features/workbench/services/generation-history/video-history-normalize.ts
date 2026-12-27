import { workbenchLogRuntimeStatus } from "@/shared/lib/generation-task-status";
import { readScopedValues } from "@/shared/lib/generation-history-store";
import { projectGenerationLogStatus, serializeGenerationMediaUrl } from "@/shared/lib/generation-history-core";
import { nanoid } from "nanoid";


import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";

import { resolveMediaUrl } from "@/shared/media/file-storage";
import { resolveImageUrl } from "@/shared/media/image-storage";



import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";

import type { ReferenceAudio } from "@/shared/types/media";

import type { GenerationLog } from "./video-workbench-types";

import { normalizeLogConfig, serializeKlingElementList, parseBackendVideoRequest } from "./video-history-config";
import { logStore, type ReferenceLimitSet } from "./video-history-base";
import { videoLogRejectsDurableSuccess } from "./video-history-parse";
import { filterTombstonedGenerationHistory } from "@/shared/lib/generation-history-tombstones";

/** 视频历史读取/归一化/序列化：过滤不可持久保存的临时地址并解析当前运行时目录。 */
export async function readStoredLogs(catalog?: AiConfig) {
    if (typeof window === "undefined") return [];
    try {
        const logs = await readScopedValues<GenerationLog>(logStore);
        return filterTombstonedGenerationHistory(await normalizeLogsSafely(logs, catalog), (log) => [log.id, log.task?.id, log.task?.providerRequestId]).sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0));
    } catch {
        return [];
    }
}

export async function normalizeLogsSafely(logs: Array<Partial<GenerationLog>>, catalog?: AiConfig) {
    const normalized = await Promise.all(
        logs.map(async (log) => {
            try {
                return await normalizeLog(log, catalog);
            } catch {
                return null;
            }
        }),
    );
    return normalized.filter((log): log is GenerationLog => Boolean(log));
}

async function safeResolveMediaUrl(storageKey: string, fallback: string, mimeType?: string) {
    try {
        return await resolveMediaUrl(storageKey, fallback, mimeType);
    } catch {
        return fallback;
    }
}

async function safeResolveImageUrl(storageKey: string | undefined, fallback: string) {
    try {
        return await resolveImageUrl(storageKey, fallback);
    } catch {
        return fallback;
    }
}

async function normalizeLog(log: Partial<GenerationLog>, catalog?: AiConfig): Promise<GenerationLog> {
    const resolvedVideo = log.video?.storageKey ? { ...log.video, url: await safeResolveMediaUrl(log.video.storageKey, log.video.url, log.video.mimeType || "video/mp4") } : log.video;
    const projection = projectGenerationLogStatus({
        status: log.status || "成功",
        runtimeStatus: workbenchLogRuntimeStatus,
        hasInvalidDurableSuccess: videoLogRejectsDurableSuccess({ status: "成功", video: resolvedVideo }),
        errorStatus: "失败",
    });
    const rejectDataUrl = projection.rejectedSuccess;
    const video = rejectDataUrl ? undefined : resolvedVideo;
    const videoReferences = await Promise.all(
        (log.videoReferences || []).map(async (item) => ({
            ...item,
            url: item.storageKey ? await safeResolveMediaUrl(item.storageKey, item.url, item.type || "video/mp4") : item.url,
        })),
    );
    const audioReferences = await Promise.all(
        (log.audioReferences || []).map(async (item) => ({
            ...item,
            url: item.storageKey ? await safeResolveMediaUrl(item.storageKey, item.url, item.type) : item.url,
        })),
    );
    const references = await Promise.all(
        (log.references || []).map(async (item) => ({
            ...item,
            dataUrl: await safeResolveImageUrl(item.storageKey, item.dataUrl),
        })),
    );
    const firstFrame = log.firstFrame ? { ...log.firstFrame, dataUrl: await safeResolveImageUrl(log.firstFrame.storageKey, log.firstFrame.dataUrl) } : null;
    const lastFrame = log.lastFrame ? { ...log.lastFrame, dataUrl: await safeResolveImageUrl(log.lastFrame.storageKey, log.lastFrame.dataUrl) } : null;
    const config = normalizeLogConfig(log);
    let task = log.task;
    // 调用方传入当前运行时模型目录，纯服务层不再反向读取 store；未传入时使用默认配置。
    const runtimeCatalog = catalog ?? defaultConfig;
    if (task && task.draft === undefined && videoSupportsDraftFinalize(catalogVideoCapability(runtimeCatalog, log.model || config.videoModel, config.videoChannelId || runtimeCatalog.videoChannelId))) {
        const request = parseBackendVideoRequest(log.requestBody, task);
        task = { ...task, draft: request.draft && !request.sourceDraftId };
    }
    return {
        id: log.id || nanoid(),
        createdAt: log.createdAt || Date.now(),
        title: log.title || log.model || "未命名",
        prompt: log.prompt || "",
        time: log.time || new Date().toLocaleString("zh-CN", { hour12: false }),
        model: log.model || config.videoModel || "",
        config,
        references,
        firstFrame,
        lastFrame,
        videoReferences,
        audioReferences,
        taskCount: log.taskCount,
        durationMs: log.durationMs || 0,
        status: projection.status,
        taskBackend: log.taskBackend,
        task,
        requestBody: log.requestBody,
        video,
        error: rejectDataUrl ? log.error || "生成视频没有可保存的引用" : log.error,
        errorDiagnostics: log.errorDiagnostics,
        lastPolledAt: log.lastPolledAt,
    };
}

export function serializeLog(log: GenerationLog): GenerationLog {
    return {
        ...log,
        references: log.references.map((item) => ({ ...item, dataUrl: serializeGenerationMediaUrl({ url: item.dataUrl, storageKey: item.storageKey }) })),
        firstFrame: log.firstFrame ? { ...log.firstFrame, dataUrl: serializeGenerationMediaUrl({ url: log.firstFrame.dataUrl, storageKey: log.firstFrame.storageKey }) } : log.firstFrame,
        lastFrame: log.lastFrame ? { ...log.lastFrame, dataUrl: serializeGenerationMediaUrl({ url: log.lastFrame.dataUrl, storageKey: log.lastFrame.storageKey }) } : log.lastFrame,
        videoReferences: log.videoReferences.map((item) => ({ ...item, url: serializeGenerationMediaUrl({ url: item.url, storageKey: item.storageKey }) })),
        audioReferences: log.audioReferences.map((item) => ({ ...item, url: serializeGenerationMediaUrl({ url: item.url, storageKey: item.storageKey }) })),
        config: { ...log.config, videoElementList: serializeKlingElementList(log.config.videoElementList) },
        video: log.video
            ? {
                  ...log.video,
                  url: serializeGenerationMediaUrl({
                      url: log.video.url,
                      storageKey: log.video.storageKey,
                      clearWithoutStorageKey: (url) => url.startsWith("data:") || url.startsWith("blob:"),
                  }),
              }
            : log.video,
    };
}

export function isSupportedAudioFile(file: File) {
    return file.type === "audio/mpeg" || file.type === "audio/mp3" || file.type === "audio/wav" || file.type === "audio/x-wav" || /\.(mp3|wav)$/i.test(file.name);
}

export function filterAudioReferencesByDuration(existing: ReferenceAudio[], next: ReferenceAudio[], limits: ReferenceLimitSet, warn: (content: string) => void) {
    const maxDurationMs = limits.audioMaxDurationMs || limits.maxDurationMs;
    const totalDurationMs = limits.audioMaxDurationMs || limits.totalDurationMs;
    if (!maxDurationMs) return next;
    let total = existing.reduce((sum, item) => sum + (item.durationMs || 0), 0);
    const accepted: ReferenceAudio[] = [];
    let skipped = false;
    for (const item of next) {
        if (item.durationMs && item.durationMs > maxDurationMs) {
            skipped = true;
            continue;
        }
        if (item.durationMs && totalDurationMs && total + item.durationMs > totalDurationMs) {
            skipped = true;
            continue;
        }
        total += item.durationMs || 0;
        accepted.push(item);
    }
    if (skipped) warn(`已忽略超过时长上限的参考音频：单个不超过 ${maxDurationMs / 1000} 秒，总时长不超过 ${totalDurationMs / 1000} 秒`);
    return accepted;
}

export function moveListItem<T>(items: T[], index: number, offset: number) {
    const targetIndex = index + offset;
    if (targetIndex < 0 || targetIndex >= items.length) return items;
    const next = [...items];
    [next[index], next[targetIndex]] = [next[targetIndex], next[index]];
    return next;
}

