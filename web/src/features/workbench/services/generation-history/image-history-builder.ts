import { nanoid } from "nanoid";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { parseImageParameters } from "@/shared/lib/image-parameters";
import { imageTaskMediaURLs, type CanvasImageTask } from "@/shared/api/image";
import { ensureImagePreview, resolveImageUrl } from "@/shared/media/image-storage";
import { workbenchLogPollableStatus, workbenchLogRuntimeStatus } from "@/shared/lib/generation-task-status";
import { formatLogTime } from "@/features/workbench/lib/workbench-shared";
import {
    generationTaskChannelId,
    projectGenerationLogStatus,
    resolveGenerationChannelId,
    serializeGenerationMediaUrl,
} from "@/shared/lib/generation-history-core";
import type { ReferenceImage } from "@/shared/types/image";
import type { GeneratedImage, GenerationLog, GenerationLogConfig } from "./image-workbench-types";
import { isDurableGeneratedImage } from "./image-history-merge";

/** 图片历史归一化与日志构建：把后端任务/本地快照统一成可展示、可持久化的日志结构。 */
export async function normalizeLog(log: Partial<GenerationLog>): Promise<GenerationLog> {
    const references = await Promise.all(
        (log.references || []).map(async (item) => ({
            ...item,
            dataUrl: await resolveImageUrl(item.storageKey, item.dataUrl),
        })),
    );
    const images = await Promise.all(
        (log.images || []).map(async (item) => {
            const dataUrl = await resolveImageUrl(item.storageKey, item.dataUrl);
            return { ...item, dataUrl };
        }),
    );
    let visibleImages = images.filter((image) => Boolean(image.dataUrl));
    if (!visibleImages.length && workbenchLogRuntimeStatus(log.status || "成功") === "success") {
        const taskImageUrl = log.task ? imageTaskMediaURLs(log.task)[0] || "" : "";
        const dataUrl = await resolveImageUrl(log.task?.storageKey, taskImageUrl);
        if (dataUrl) {
            visibleImages.push({
                id: log.task?.id || log.id || nanoid(),
                dataUrl,
                storageKey: log.task?.storageKey,
                durationMs: log.durationMs || 0,
                width: log.task?.width || 0,
                height: log.task?.height || 0,
                bytes: log.task?.bytes || 0,
                mimeType: log.task?.mimeType,
            });
        }
    }
    const projection = projectGenerationLogStatus({
        status: log.status || "成功",
        runtimeStatus: workbenchLogRuntimeStatus,
        hasInvalidDurableSuccess: visibleImages.length > 0 && visibleImages.every((image) => !isDurableGeneratedImage(image)),
        errorStatus: "失败",
    });
    const resolvedStatus = projection.status;
    const rejectedSuccess = projection.rejectedSuccess;
    if (workbenchLogRuntimeStatus(resolvedStatus) === "success") {
        visibleImages = visibleImages.filter((image) => isDurableGeneratedImage(image));
    } else if (rejectedSuccess) {
        visibleImages = [];
    }
    await Promise.all(visibleImages.map((image) => ensureImagePreview(`image-result:${image.id}`, image.dataUrl, image.storageKey, image.storageKey || image.dataUrl, true)));
    const config = normalizeLogConfig(log);
    return {
        id: log.id || nanoid(),
        createdAt: log.createdAt || Date.now(),
        title: log.title || log.model || "未命名",
        prompt: log.prompt || log.title || "",
        time: log.time || new Date().toLocaleString("zh-CN", { hour12: false }),
        model: log.model || config.imageModel || "",
        config,
        references,
        durationMs: log.durationMs || 0,
        successCount: rejectedSuccess ? 0 : (log.successCount ?? log.imageCount ?? 0),
        failCount: rejectedSuccess ? Math.max(1, log.failCount || 0) : log.failCount || 0,
        imageCount: rejectedSuccess ? 0 : log.imageCount || log.successCount || 0,
        size: log.size || config.size || "",
        quality: log.quality || config.quality || "",
        status: resolvedStatus,
        images: visibleImages,
        thumbnails: visibleImages.map((image) => image.dataUrl),
        errors: rejectedSuccess && !(log.errors || []).length ? ["生成图片没有可保存的引用"] : log.errors || [],
        errorDetails: log.errorDetails || [],
        categoryIds: Array.isArray(log.categoryIds) ? log.categoryIds : [],
        workflowId: log.workflowId,
        workflowName: log.workflowName,
        workflowInputs: log.workflowInputs,
        workflowTaskId: log.workflowTaskId,
        taskBackend: log.taskBackend,
        task: log.task,
        lastPolledAt: log.lastPolledAt,
    };
}

function persistableImageUrl(dataUrl?: string, storageKey?: string) {
    return serializeGenerationMediaUrl({
        url: dataUrl,
        storageKey,
        clearWithoutStorageKey: (url) => url.startsWith("data:image/"),
    });
}

export function serializeLog(log: GenerationLog): GenerationLog {
    const images = log.images.map((image) => ({ ...image, dataUrl: persistableImageUrl(image.dataUrl, image.storageKey) }));
    return {
        ...log,
        references: log.references.map((item) => ({ ...item, dataUrl: persistableImageUrl(item.dataUrl, item.storageKey) })),
        images,
        thumbnails: images.map((image) => image.dataUrl),
    };
}

function normalizeLogConfig(log: Partial<GenerationLog>): GenerationLogConfig {
    const taskChannelId = imageTaskChannelId(log.task);
    const rawParams = log.config?.imageParameters;
    const parsedParams = rawParams !== undefined ? parseImageParameters(rawParams) : undefined;
    const imageResolution = typeof log.config?.imageResolution === "string" && log.config.imageResolution ? log.config.imageResolution : undefined;
    const imageOutputFormat = typeof log.config?.imageOutputFormat === "string" && log.config.imageOutputFormat ? log.config.imageOutputFormat : undefined;
    const workflowFieldValues =
        log.config?.workflowFieldValues &&
        typeof log.config.workflowFieldValues === "object" &&
        !Array.isArray(log.config.workflowFieldValues) &&
        Object.keys(log.config.workflowFieldValues).length > 0
            ? { ...log.config.workflowFieldValues }
            : undefined;
    return {
        model: log.config?.model || log.model || "",
        imageModel: log.config?.imageModel || log.model || "",
        activeChannelId: taskChannelId || log.config?.activeChannelId || log.config?.imageChannelId || "",
        imageChannelId: taskChannelId || log.config?.imageChannelId || log.config?.activeChannelId || "",
        quality: log.config?.quality || log.quality || "",
        size: log.config?.size || log.size || "",
        count: log.config?.count || String(log.imageCount || log.successCount || 1),
        ...(imageResolution !== undefined ? { imageResolution } : {}),
        ...(parsedParams && Object.keys(parsedParams).length ? { imageParameters: parsedParams } : {}),
        ...(imageOutputFormat !== undefined ? { imageOutputFormat } : {}),
        ...(workflowFieldValues ? { workflowFieldValues } : {}),
    };
}

export function imageTaskChannelId(task?: CanvasImageTask | null) {
    return generationTaskChannelId(task);
}

export function resolveImageChannelId(config: AiConfig, model: string, ...preferredIds: Array<string | undefined>) {
    return resolveGenerationChannelId(config, model, ...preferredIds);
}

export function buildGenerationLogConfig(config: AiConfig): GenerationLogConfig {
    const parsedParams = parseImageParameters(config.imageParameters);
    const workflowFieldValues =
        config.workflowFieldValues &&
        typeof config.workflowFieldValues === "object" &&
        !Array.isArray(config.workflowFieldValues) &&
        Object.keys(config.workflowFieldValues).length > 0
            ? { ...config.workflowFieldValues }
            : undefined;
    return {
        model: config.model,
        imageModel: config.imageModel,
        activeChannelId: config.imageChannelId || config.activeChannelId,
        imageChannelId: config.imageChannelId,
        quality: config.quality,
        size: config.size,
        count: config.count,
        ...(config.imageResolution ? { imageResolution: config.imageResolution } : {}),
        ...(Object.keys(parsedParams).length ? { imageParameters: parsedParams } : {}),
        ...(config.imageOutputFormat ? { imageOutputFormat: config.imageOutputFormat } : {}),
        ...(workflowFieldValues ? { workflowFieldValues } : {}),
    };
}

export function buildLog({
    id,
    prompt,
    model,
    config,
    references,
    durationMs,
    successCount,
    failCount,
    status,
    images,
    errors,
    errorDetails,
    categoryIds,
    workflowId,
    workflowName,
    workflowInputs,
    taskBackend,
    task,
    lastPolledAt,
    createdAt,
    time,
}: {
    id?: string;
    prompt: string;
    model: string;
    config: GenerationLogConfig;
    references: ReferenceImage[];
    durationMs: number;
    successCount: number;
    failCount: number;
    status: GenerationLog["status"];
    images: GeneratedImage[];
    errors: string[];
    errorDetails?: string[];
    categoryIds?: string[];
    workflowId?: string;
    workflowName?: string;
    workflowInputs?: Record<string, unknown>;
    taskBackend?: "account" | "workflow";
    task?: CanvasImageTask;
    lastPolledAt?: number;
    createdAt?: number;
    time?: string;
}): GenerationLog {
    const logConfig = config;
    const logCreatedAt = createdAt || Date.now();
    return {
        id: id || nanoid(),
        createdAt: logCreatedAt,
        title: prompt.slice(0, 12) || "未命名",
        prompt,
        time: time || formatLogTime(logCreatedAt),
        model,
        config: logConfig,
        references,
        durationMs,
        successCount,
        failCount,
        imageCount: workbenchLogPollableStatus(status) ? 0 : Number(logConfig.count) || successCount,
        size: logConfig.size,
        quality: logConfig.quality,
        status,
        images,
        thumbnails: images.map((image) => image.dataUrl),
        errors,
        errorDetails,
        categoryIds: categoryIds || [],
        workflowId,
        workflowName,
        workflowInputs,
        taskBackend,
        task,
        lastPolledAt,
    };
}
