import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { nanoid } from "nanoid";
import { generationMediaItem, mediaFromGenerationTask, sliceGenerationResultJson, stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task";
import { canvasImageTaskErrorMessage, imageTaskMediaURLs, type CanvasImageTask } from "@/shared/api/image";
import { isWorkflowTaskId } from "@/shared/api/workflow-generation";
import { deleteUnusedImagePreviews } from "@/shared/media/image-storage";
import { createDeliveryReceipt } from "@/shared/lib/delivery-receipt";

import { IMAGE_CATEGORY_STORE_KEY, imageCategoryStore, imageLogStore, readScopedValues } from "@/shared/lib/generation-history-store";
import { filterTombstonedGenerationHistory, isGenerationHistoryTombstoned } from "@/shared/lib/generation-history-tombstones";
import {
    mergeRemoteLocalGenerationHistory,
    parseGenerationTimestamp,
    replaceStoredGenerationHistory,
} from "@/shared/lib/generation-history-core";
import type { GeneratedImage, GenerationCategory, GenerationLog } from "./image-workbench-types";
import { formatLogTime } from "@/features/workbench/lib/workbench-shared";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus, workbenchLogPollableStatus, workbenchLogRuntimeStatus } from "@/shared/lib/generation-task-status";

export function imageUsesWorkflowProvider(config: AiConfig, model = config.imageModel || config.model) {
    return isWorkflowProviderProtocol(catalogModelProtocol({ ...config, model, imageModel: model }, model, config.imageChannelId || config.activeChannelId));
}

export function imageLogUsesWorkflow(log: { taskBackend?: string; task?: { id?: string } }) {
    return log.taskBackend === "workflow" || isWorkflowTaskId(log.task?.id);
}


export const CATEGORY_STORE_KEY = IMAGE_CATEGORY_STORE_KEY;
export const RESULT_VIEW_MODE_KEY = "mfncanvas:image-result-view-mode";
export const IMAGE_TASK_POLL_INTERVAL_MS = 10000;
export const WORKFLOW_BUTTON_POSITION_KEY = "mfncanvas:workflow-button-position";
export const logStore = imageLogStore;
export const categoryStore = imageCategoryStore;


import { dedupeGenerationLogs, imageLogIdentityKeys, imageTaskIdentityKeys, imageTaskSourceId, isDurableGeneratedImage } from "./image-history-merge";
import { buildGenerationLogConfig, buildLog, normalizeLog, serializeLog } from "./image-history-builder";

export { shouldDeleteReferenceFile, disposableLogStorageKeys, createWorkflowResultId, updateResultByLogId, mergePendingLogResults, imageTaskIdentityKeys, imageLogIdentityKeys, imageResultIdentityKeys, imageResultMatchesLog, dedupeGenerationLogs } from "./image-history-merge";
export { serializeLog, imageTaskChannelId, resolveImageChannelId, buildGenerationLogConfig, buildLog } from "./image-history-builder";

export function imageLogTaskId(log: GenerationLog) {
    return log.task?.id || "";
}

export function isRecoverableImageTask(task: CanvasImageTask) {
    return !isCompletedImageTask(task) && !isFailedImageTask(task) && !generationTaskStoppedStatus(task.status);
}

function isCompletedImageTask(task: CanvasImageTask) {
    return generationTaskCompletedStatus(task.status);
}

function isFailedImageTask(task: CanvasImageTask) {
    return generationTaskFailedStatus(task.status);
}

export function mergeBackendImageTasks(logs: GenerationLog[], tasks: CanvasImageTask[], config: AiConfig) {
    const nextLogs = filterTombstonedGenerationHistory(logs, imageLogIdentityKeys);
    const byKey = new Map<string, GenerationLog>();
    nextLogs.forEach((log) => imageLogIdentityKeys(log).forEach((key) => byKey.set(key, log)));
    tasks.forEach((task) => {
        if (isGenerationHistoryTombstoned(imageTaskIdentityKeys(task))) return;
        const existing = imageTaskIdentityKeys(task)
            .map((key) => byKey.get(key))
            .find(Boolean);
        if (existing) {
            const index = nextLogs.findIndex((log) => log.id === existing.id);
            if (index >= 0) {
                const nextLog = { ...existing, taskBackend: existing.taskBackend || (isWorkflowTaskId(task.id) ? "workflow" : undefined), task, lastPolledAt: existing.lastPolledAt || Date.now() };
                nextLogs[index] = nextLog;
                imageLogIdentityKeys(nextLog).forEach((key) => byKey.set(key, nextLog));
            }
            return;
        }
        const sourceId = imageTaskSourceId(task);
        const startedAt = parseImageTaskTime(task.startedAt ?? task.createdAt) || Date.now();
        const nextLog = buildLog({
            id: sourceId || task.id,
            prompt: task.prompt || "",
            model: task.model || config.imageModel || config.model,
            config: buildGenerationLogConfig({ ...config, model: task.model || config.imageModel || config.model, count: "1" }),
            references: [],
            durationMs: 0,
            successCount: 0,
            failCount: 0,
            status: "生成中",
            images: [],
            errors: [],
            errorDetails: [],
            categoryIds: [],
            taskBackend: isWorkflowTaskId(task.id) ? "workflow" : undefined,
            task,
            lastPolledAt: Date.now(),
            createdAt: startedAt,
            time: formatLogTime(startedAt),
        });
        nextLogs.unshift(nextLog);
        imageLogIdentityKeys(nextLog).forEach((key) => byKey.set(key, nextLog));
    });
    return dedupeGenerationLogs(nextLogs);
}

export function canvasImageTaskDeleteId(task?: CanvasImageTask | null) {
    const id = task?.id?.trim() || "";
    if (!id) return "";
    const split = id.indexOf(":");
    return split > 0 ? id.slice(0, split) : id;
}

export function imageLogsFromTask(log: GenerationLog, task: CanvasImageTask): GenerationLog[] {
    const media = mediaFromGenerationTask(task, "image");
    const urls = media.urls;
    if (urls.length <= 1) return [imageLogFromTask(log, task)];
    const parentTaskId = task.id;

    return urls.map((url, index) => {
        const output = task.outputs?.find((item) => item.outputIndex === index) || task.outputs?.[index];
        const item = media.media[index];
        const stored = task.imageStorage?.[index] || task.imageStorage?.find((image) => image?.url === url) || null;
        const resultJson = sliceGenerationResultJson(task.resultJson, index, "image")
            || stringifyGenerationResultJson({
                mode: "image",
                media: [generationMediaItem("image", {
                    storageKey: item?.storageKey || stored?.storageKey,
                    url,
                    width: item?.width || stored?.width,
                    height: item?.height || stored?.height,
                    bytes: item?.bytes || stored?.bytes,
                    mimeType: item?.mimeType || stored?.mimeType,
                })],
            });
        const nextLog = imageLogFromTask(
            {
                ...log,
                id: index === 0 ? log.id : `${log.id}:${index}`,
            },
            {
                ...task,
                id: index === 0 ? task.id : `${parentTaskId}:${index}`,
                url,
                resultJson,
                outputs: [{
                    outputIndex: index,
                    mediaType: "image",
                    providerArtifactRef: output?.providerArtifactRef || item?.storageKey || stored?.storageKey,
                    materializedAssetId: output?.materializedAssetId,
                }],
                storageKey: item?.storageKey || stored?.storageKey,
                bytes: item?.bytes || stored?.bytes || 0,
                mimeType: item?.mimeType || stored?.mimeType || task.mimeType,
                width: item?.width || stored?.width || (index === 0 ? task.width : undefined),
                height: item?.height || stored?.height || (index === 0 ? task.height : undefined),
                imageStorage: stored ? [stored] : undefined,
            },
        );

        return {
            ...nextLog,
            images: nextLog.images.map((image) => ({
                ...image,
                id: index === 0 ? task.id : `${parentTaskId}:${index}`,
            })),
        };
    });
}

export function imageLogFromTask(log: GenerationLog, task: CanvasImageTask): GenerationLog {
    const startedAt = parseImageTaskTime(task.startedAt ?? task.createdAt) || log.createdAt;
    const durationMs = Date.now() - startedAt;
    if (isFailedImageTask(task)) {
        const message = canvasImageTaskErrorMessage(task) || "图片生成失败";
        return { ...log, task, status: "失败", durationMs, failCount: 1, errors: [message], errorDetails: [message], lastPolledAt: Date.now() };
    }
    if (isCompletedImageTask(task)) {
        const url = imageTaskMediaURLs(task)[0] || task.imageStorage?.[0]?.url || "";
        if (!url) {
            return { ...log, task, status: "失败", durationMs, failCount: 1, errors: ["图片生成完成但没有返回图片地址"], errorDetails: [JSON.stringify(task, null, 2)], lastPolledAt: Date.now() };
        }
        const media = mediaFromGenerationTask(task, "image");
        const item = media.media[0];
        const output = task.outputs?.find((candidate) => candidate.outputIndex === 0) || task.outputs?.[0];
        const stored = task.imageStorage?.find((image) => image && (image.url === url || (item?.storageKey && image.storageKey === item.storageKey))) || task.imageStorage?.[0] || null;
        const storageKey = item?.storageKey || output?.providerArtifactRef || stored?.storageKey;
        const image: GeneratedImage = {
            id: task.id,
            dataUrl: url,
            storageKey,
            durationMs,
            width: item?.width || stored?.width || 0,
            height: item?.height || stored?.height || 0,
            bytes: item?.bytes || stored?.bytes || 0,
            mimeType: item?.mimeType || stored?.mimeType,
            deliveryReceipt: createDeliveryReceipt({
                sourceKind: "task",
                taskId: task.id,
                outputIndex: 0,
                targetNodeId: `workbench:${log.id}`,
                intent: "asset-only",
                resourceKey: storageKey || url,
            }),
        };
        if (!isDurableGeneratedImage(image)) {
            return { ...log, task, status: "失败", durationMs, failCount: 1, successCount: 0, imageCount: 0, images: [], thumbnails: [], errors: ["生成图片没有可保存的引用"], errorDetails: ["生成图片没有可保存的引用"], lastPolledAt: Date.now() };
        }
        return { ...log, task, status: "成功", durationMs, successCount: 1, failCount: 0, imageCount: 1, images: [image], thumbnails: [url], errors: [], errorDetails: [], lastPolledAt: Date.now() };
    }
    return { ...log, task, durationMs, lastPolledAt: Date.now() };
}

function parseImageTaskTime(value: unknown) {
    return parseGenerationTimestamp(value);
}

export async function readStoredLogs() {
    if (typeof window === "undefined") return [];
    try {
        const values = await readScopedValues<GenerationLog>(logStore);
        const logs = await Promise.all(values.map(normalizeLog));
        return filterTombstonedGenerationHistory(dedupeGenerationLogs(logs), imageLogIdentityKeys);
    } catch {
        return [];
    }
}

export async function readStoredCategories() {
    if (typeof window === "undefined") return [];
    try {
        const value = await categoryStore.getItem<GenerationCategory[]>(CATEGORY_STORE_KEY);
        return Array.isArray(value) ? value.filter((item) => item.id && item.name).sort((a, b) => a.createdAt - b.createdAt) : [];
    } catch {
        return [];
    }
}

export async function replaceStoredImageHistory(logs: GenerationLog[], categories: GenerationCategory[]) {
    await replaceStoredGenerationHistory({
        store: logStore,
        entries: logs,
        keyOf: (log) => log.id,
        serialize: serializeLog,
        strategy: "clear",
        afterReplace: async (nextLogs) => {
            await categoryStore.setItem(CATEGORY_STORE_KEY, categories);
            await deleteUnusedImagePreviews("image-result:", new Set(nextLogs.flatMap((log) => log.images.map((image) => `image-result:${image.id}`))));
        },
    });
}

export function withWorkflowLogCategories(logs: GenerationLog[], categories: GenerationCategory[]) {
    const byName = new Map(categories.map((category) => [category.name, category]));
    const byId = new Map(categories.map((category) => [category.id, category]));
    let nextCategories = categories;
    let categoriesChanged = false;
    let logsChanged = false;
    const ensureCategory = (name: string, preferredId?: string) => {
        const trimmed = name.trim();
        if (!trimmed) return null;
        const existing = byName.get(trimmed);
        if (existing) return existing;
        const id = preferredId && !byId.has(preferredId) ? preferredId : nanoid();
        const category = { id, name: trimmed, createdAt: Date.now() };
        if (!categoriesChanged) nextCategories = [...categories];
        categoriesChanged = true;
        nextCategories.push(category);
        byName.set(trimmed, category);
        byId.set(id, category);
        return category;
    };
    const nextLogs = logs.map((log) => {
        const workflowName = log.workflowName?.trim();
        if (!workflowName) return log;
        const missingCategoryId = log.categoryIds.find((id) => !byId.has(id));
        const category = ensureCategory(workflowName, missingCategoryId);
        if (!category || log.categoryIds.includes(category.id)) return log;
        logsChanged = true;
        return { ...log, categoryIds: [...log.categoryIds, category.id] };
    });
    return { logs: logsChanged ? nextLogs : logs, categories: categoriesChanged ? nextCategories : categories };
}

function isClientImageTaskId(value?: string) {
    return typeof value === "string" && value.startsWith("client_image_task_");
}


export function generationLogRejectsDurableSuccess(log: GenerationLog) {
    if (workbenchLogRuntimeStatus(log.status) !== "success") return false;
    return log.images.some((image) => !isDurableGeneratedImage(image));
}

function shouldPreserveLocalImageLogDuringRemoteMerge(log: GenerationLog, remoteKeys: Set<string>) {
    if (generationLogRejectsDurableSuccess(log)) return false;
    const clientOnly = isClientImageTaskId(log.task?.id) && !log.task?.source && !log.task?.sourceId;
    const pending = workbenchLogPollableStatus(log.status) && !log.images.length && !log.task;
    const localUnsynced = clientOnly;
    if (!localUnsynced && !pending) return false;
    const keys = imageLogIdentityKeys(log);
    return !keys.length || !keys.some((key) => remoteKeys.has(key));
}

export async function mergeGenerationLogs(remoteLogs: GenerationLog[], localLogs: GenerationLog[]) {
    const merged = await mergeRemoteLocalGenerationHistory({
        remoteLogs,
        localLogs,
        normalize: normalizeLog,
        identityKeys: imageLogIdentityKeys,
        shouldPreserveLocal: shouldPreserveLocalImageLogDuringRemoteMerge,
        dedupe: dedupeGenerationLogs,
    });
    return filterTombstonedGenerationHistory(merged, imageLogIdentityKeys);
}



