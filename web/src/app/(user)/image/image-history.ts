import localforage from "localforage";
import { catalogModelProtocol, normalizeLocalChannels, withResolvedChannelMode, type AiConfig } from "@/stores/use-config-store";
import { isWorkflowProviderProtocol } from "@/lib/model-channel";
import { createScopedLocalforageStore } from "@/lib/scoped-localforage";
import { nanoid } from "nanoid";
import { generationMediaItem, mediaFromGenerationTask, sliceGenerationResultJson, stringifyGenerationResultJson } from "@/services/api/generation-task";
import { canvasImageTaskErrorMessage, imageTaskMediaURLs, type CanvasImageTask } from "@/services/api/image";
import { isWorkflowTaskId } from "@/services/api/workflow-generation";
import { deleteUnusedImagePreviews, ensureImagePreview, resolveImageUrl } from "@/services/image-storage";
import type { ReferenceImage } from "@/types/image";
import type { GeneratedImage, GenerationCategory, GenerationLog, GenerationLogConfig, GenerationResult, RequestSnapshot } from "./image-workbench-types";
import { formatLogTime } from "../workbench/workbench-shared";

export function imageUsesWorkflowProvider(config: AiConfig, model = config.imageModel || config.model) {
    return isWorkflowProviderProtocol(catalogModelProtocol({ ...config, model, imageModel: model }, model, config.imageChannelId || config.activeChannelId));
}

export function imageLogUsesWorkflow(log: { taskBackend?: string; task?: { id?: string } }) {
    return log.taskBackend === "workflow" || isWorkflowTaskId(log.task?.id);
}

export const LOG_STORE_KEY = "mfncanvas:image_generation_logs";
export const CATEGORY_STORE_KEY = "mfncanvas:image_generation_categories";
export const WORKBENCH_LAYOUT_KEY = "mfncanvas:image-workbench-layout";
export const RESULT_VIEW_MODE_KEY = "mfncanvas:image-result-view-mode";
export const IMAGE_TASK_POLL_INTERVAL_MS = 10000;
export const WORKFLOW_BUTTON_POSITION_KEY = "mfncanvas:workflow-button-position";
export const logStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "image_generation_logs" }));
export const categoryStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "image_generation_categories" }));

export function createPendingResult(id: string, snapshot: RequestSnapshot): GenerationResult {
    return {
        id,
        status: "pending",
        createdAt: Date.now(),
        prompt: snapshot.text,
        model: snapshot.displayConfig.imageModel || snapshot.displayConfig.model,
        config: snapshot.displayConfig,
        references: snapshot.references,
    };
}

export function generationLogStorageKeys(log: GenerationLog) {
    return [...log.images.map((image) => image.storageKey), ...log.references.filter(isDisposableReferenceFile).map((image) => image.storageKey)].filter((key): key is string => Boolean(key));
}

export function referenceUsedByGeneration(reference: ReferenceImage, logs: GenerationLog[], results: GenerationResult[]) {
    if (!reference.storageKey) return false;
    return logs.some((log) => log.references.some((item) => item.storageKey === reference.storageKey)) || results.some((result) => result.references.some((item) => item.storageKey === reference.storageKey));
}

export function shouldDeleteReferenceFile(reference: ReferenceImage, logs: GenerationLog[], results: GenerationResult[]) {
    if (!reference.storageKey) return false;
    if (!isDisposableReferenceFile(reference)) return false;
    return !referenceUsedByGeneration(reference, logs, results);
}

export function isDisposableReferenceFile(reference: ReferenceImage) {
    const item = reference as ReferenceImage & { temporary?: boolean; source?: string };
    return item.temporary === true || item.source === "upload" || item.source === "clipboard";
}

export function disposableLogStorageKeys(deletedLogs: GenerationLog[], remainingLogs: GenerationLog[]) {
    const deletedKeys = new Set(deletedLogs.flatMap(generationLogStorageKeys));
    const retainedKeys = new Set(remainingLogs.flatMap(generationLogStorageKeys));
    return [...deletedKeys].filter((key) => !retainedKeys.has(key));
}

export function createWorkflowResultId(taskId: string, index: number) {
    return `${taskId}:${index}`;
}

export function updateResultByLogId(results: GenerationResult[], logId: string, next: Partial<GenerationResult>) {
    const keys = new Set(uniqueStrings([logId, ...imageTaskIdentityKeys(next.task)]));
    return results.map((item) => (imageResultIdentityKeys(item).some((key) => keys.has(key)) ? { ...item, ...next } : item));
}

export function mergePendingLogResults(results: GenerationResult[], logs: GenerationLog[]) {
    const updatedResults = results.map((result) => {
        const resultKeys = new Set(imageResultIdentityKeys(result));
        const log = logs.find((item) => imageLogIdentityKeys(item).some((key) => resultKeys.has(key)));
        return log ? { ...result, id: log.id, taskLogId: log.id, task: log.task, progress: log.task?.progress ?? result.progress, durationMs: log.durationMs || result.durationMs, lastPolledAt: log.lastPolledAt || result.lastPolledAt } : result;
    });
    const existingIds = new Set(updatedResults.flatMap(imageResultIdentityKeys));
    const pendingResults = logs.filter((log) => !imageLogIdentityKeys(log).some((key) => existingIds.has(key))).map((log) => createResultFromImageLog(log, "pending"));
    return dedupeGenerationResults([...pendingResults, ...updatedResults]).sort((a, b) => b.createdAt - a.createdAt);
}

export function stringRecordValue(record: unknown, key: string) {
    if (!record || typeof record !== "object") return "";
    const value = (record as Record<string, unknown>)[key];
    return typeof value === "string" ? value.trim() : "";
}

export function uniqueStrings(values: Array<string | undefined>) {
    return Array.from(new Set(values.map((value) => value?.trim()).filter((value): value is string => Boolean(value))));
}

export function imageTaskSourceId(task?: CanvasImageTask) {
    return task?.sourceId?.trim() || "";
}

export function imageTaskIdentityKeys(task?: CanvasImageTask) {
    return uniqueStrings([task?.id, imageTaskSourceId(task)]);
}

export function imageLogIdentityKeys(log: GenerationLog) {
    const taskKeys = (log.task ? imageTaskMediaURLs(log.task).length : 0) > 1 ? [] : imageTaskIdentityKeys(log.task);
    return uniqueStrings([log.id, ...taskKeys, ...log.images.flatMap((image) => [image.id, image.storageKey])]);
}

export function imageResultIdentityKeys(result: GenerationResult) {
    return uniqueStrings([result.id, result.taskLogId, ...imageTaskIdentityKeys(result.task), result.image?.id, result.image?.storageKey]);
}

export function imageResultMatchesLog(result: GenerationResult, log: GenerationLog) {
    const keys = new Set(imageLogIdentityKeys(log));
    return imageResultIdentityKeys(result).some((key) => keys.has(key));
}

export function generationLogRank(log: GenerationLog) {
    return (log.status === "成功" ? 1000 : log.status === "失败" ? 700 : 0) + log.images.length * 100 + log.successCount * 20 + log.failCount * 10 + (log.task ? 5 : 0) + (imageTaskSourceId(log.task) === log.id ? 8 : 0);
}

export function preferGenerationLog(next: GenerationLog, current: GenerationLog) {
    const nextSourceId = imageTaskSourceId(next.task);
    const currentSourceId = imageTaskSourceId(current.task);
    if (current.id && nextSourceId === current.id) return false;
    if (next.id && currentSourceId === next.id) return true;
    const nextRank = generationLogRank(next);
    const currentRank = generationLogRank(current);
    if (nextRank !== currentRank) return nextRank > currentRank;
    return next.createdAt >= current.createdAt;
}

export function mergeLogIdentityData(primary: GenerationLog, duplicate: GenerationLog) {
    return {
        ...primary,
        task: primary.task || duplicate.task,
        lastPolledAt: primary.lastPolledAt || duplicate.lastPolledAt,
        images: primary.images.length ? primary.images : duplicate.images,
        thumbnails: primary.thumbnails.length ? primary.thumbnails : duplicate.thumbnails,
        successCount: primary.successCount || duplicate.successCount,
        imageCount: primary.imageCount || duplicate.imageCount,
        failCount: primary.failCount || duplicate.failCount,
        errors: primary.errors.length ? primary.errors : duplicate.errors,
        errorDetails: primary.errorDetails?.length ? primary.errorDetails : duplicate.errorDetails,
    };
}

export function dedupeGenerationLogs(logs: GenerationLog[]) {
    const merged: GenerationLog[] = [];
    const byKey = new Map<string, number>();
    logs.forEach((log) => {
        const keys = imageLogIdentityKeys(log);
        const index = keys.map((key) => byKey.get(key)).find((value): value is number => value !== undefined);
        if (index === undefined) {
            merged.push(log);
            keys.forEach((key) => byKey.set(key, merged.length - 1));
            return;
        }
        const current = merged[index];
        const primary = preferGenerationLog(log, current) ? log : current;
        const duplicate = primary === log ? current : log;
        const nextLog = mergeLogIdentityData(primary, duplicate);
        merged[index] = nextLog;
        uniqueStrings([...imageLogIdentityKeys(current), ...imageLogIdentityKeys(log), ...imageLogIdentityKeys(nextLog)]).forEach((key) => byKey.set(key, index));
    });
    return merged.sort((a, b) => b.createdAt - a.createdAt);
}

export function generationResultRank(result: GenerationResult) {
    return (result.status === "success" ? 1000 : result.status === "failed" ? 700 : 0) + (result.image ? 100 : 0) + (result.task ? 5 : 0) + (imageTaskSourceId(result.task) === result.id ? 8 : 0);
}

export function dedupeGenerationResults(results: GenerationResult[]) {
    const merged: GenerationResult[] = [];
    const byKey = new Map<string, number>();
    results.forEach((result) => {
        const keys = imageResultIdentityKeys(result);
        const index = keys.map((key) => byKey.get(key)).find((value): value is number => value !== undefined);
        if (index === undefined) {
            merged.push(result);
            keys.forEach((key) => byKey.set(key, merged.length - 1));
            return;
        }
        const current = merged[index];
        const resultSourceId = imageTaskSourceId(result.task);
        const currentSourceId = imageTaskSourceId(current.task);
        const next = current.id && resultSourceId === current.id ? current : result.id && currentSourceId === result.id ? result : generationResultRank(result) >= generationResultRank(current) ? result : current;
        merged[index] = next;
        uniqueStrings([...imageResultIdentityKeys(current), ...imageResultIdentityKeys(result), ...imageResultIdentityKeys(next)]).forEach((key) => byKey.set(key, index));
    });
    return merged;
}

export function createResultFromImageLog(log: GenerationLog, status: GenerationResult["status"]): GenerationResult {
    return {
        id: log.id,
        taskLogId: log.id,
        status,
        createdAt: log.createdAt,
        prompt: log.prompt,
        model: log.model,
        config: log.config,
        references: log.references,
        workflowId: log.workflowId,
        workflowName: log.workflowName,
        workflowInputs: log.workflowInputs,
        workflowTaskId: log.workflowTaskId || log.workflowId,
        taskBackend: log.taskBackend,
        task: log.task,
        progress: log.task?.progress,
        lastPolledAt: log.lastPolledAt,
    };
}

export function imageLogTaskId(log: GenerationLog) {
    return log.task?.id || "";
}

export function isRecoverableImageTask(task: CanvasImageTask) {
    return !isCompletedImageTask(task) && !isFailedImageTask(task);
}

export function isCompletedImageTask(task: CanvasImageTask) {
    return ["completed", "complete", "done", "succeeded", "success"].includes((task.status || "").toLowerCase());
}

export function isFailedImageTask(task: CanvasImageTask) {
    return ["failed", "fail", "error", "cancelled", "canceled"].includes((task.status || "").toLowerCase());
}

export function mergeBackendImageTasks(logs: GenerationLog[], tasks: CanvasImageTask[], config: AiConfig) {
    const nextLogs = [...logs];
    const byKey = new Map<string, GenerationLog>();
    nextLogs.forEach((log) => imageLogIdentityKeys(log).forEach((key) => byKey.set(key, log)));
    tasks.forEach((task) => {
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
            config: buildGenerationLogConfig({ ...config, model: task.model || config.imageModel || config.model, imageOutputFormat: "", count: "1" }),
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
        const image: GeneratedImage = {
            id: task.id,
            dataUrl: url,
            storageKey: item?.storageKey || output?.providerArtifactRef || stored?.storageKey,
            durationMs,
            width: item?.width || stored?.width || 0,
            height: item?.height || stored?.height || 0,
            bytes: item?.bytes || stored?.bytes || 0,
            mimeType: item?.mimeType || stored?.mimeType,
        };
        if (!isDurableGeneratedImage(image)) {
            return { ...log, task, status: "失败", durationMs, failCount: 1, successCount: 0, imageCount: 0, images: [], thumbnails: [], errors: ["生成图片没有可保存的引用"], errorDetails: ["生成图片没有可保存的引用"], lastPolledAt: Date.now() };
        }
        return { ...log, task, status: "成功", durationMs, successCount: 1, failCount: 0, imageCount: 1, images: [image], thumbnails: [url], errors: [], errorDetails: [], lastPolledAt: Date.now() };
    }
    return { ...log, task, durationMs, lastPolledAt: Date.now() };
}

export function parseImageTaskTime(value: unknown) {
    if (typeof value === "number") return value > 100000000000 ? value : value * 1000;
    if (typeof value !== "string" || !value.trim()) return 0;
    const numeric = Number(value);
    if (Number.isFinite(numeric)) return numeric > 100000000000 ? numeric : numeric * 1000;
    const parsed = Date.parse(value);
    return Number.isFinite(parsed) ? parsed : 0;
}

export async function readStoredLogs() {
    if (typeof window === "undefined") return [];
    try {
        const values: GenerationLog[] = [];
        await logStore.iterate<GenerationLog, void>((value) => {
            values.push(value);
        });
        const logs = await Promise.all(values.map(normalizeLog));
        return dedupeGenerationLogs(logs);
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
    if (typeof window === "undefined") return;
    await logStore.clear();
    await Promise.all(logs.map((log) => logStore.setItem(log.id, serializeLog(log))));
    await categoryStore.setItem(CATEGORY_STORE_KEY, categories);
    await deleteUnusedImagePreviews("image-result:", new Set(logs.flatMap((log) => log.images.map((image) => `image-result:${image.id}`))));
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

export function isClientImageTaskId(value?: string) {
    return typeof value === "string" && value.startsWith("client_image_task_");
}

export function isDurableGeneratedImage(image: { dataUrl?: string; storageKey?: string }) {
    const key = image.storageKey?.trim() || "";
    const url = (image.dataUrl || "").trim();
    if (key.startsWith("image:")) return false;
    if (key.startsWith("file:") || key.startsWith("resource:") || key.startsWith("comfy:")) return true;
    if (url.startsWith("data:") || url.startsWith("blob:")) return false;
    if (!key && !url) return false;
    return true;
}

export function generationLogRejectsDurableSuccess(log: GenerationLog) {
    if (log.status !== "成功") return false;
    return log.images.some((image) => !isDurableGeneratedImage(image));
}

export function shouldPreserveLocalImageLogDuringRemoteMerge(log: GenerationLog, remoteKeys: Set<string>) {
    if (generationLogRejectsDurableSuccess(log)) return false;
    const clientOnly = isClientImageTaskId(log.task?.id) && !log.task?.source && !log.task?.sourceId;
    const pending = log.status === "生成中" && !log.images.length && !log.task;
    const localUnsynced = clientOnly || (!(log.config.channelMode === "remote" || log.task) && (log.status !== "成功" || log.images.length > 0));
    if (!localUnsynced && !pending) return false;
    const keys = imageLogIdentityKeys(log);
    return !keys.length || !keys.some((key) => remoteKeys.has(key));
}

export async function mergeGenerationLogs(remoteLogs: GenerationLog[], localLogs: GenerationLog[]) {
    const normalizedRemote = await Promise.all(remoteLogs.map(normalizeLog));
    const normalizedLocal = await Promise.all(localLogs.map(normalizeLog));
    const remoteKeys = new Set(normalizedRemote.flatMap(imageLogIdentityKeys));
    const preservedLocal = normalizedLocal.filter((log) => shouldPreserveLocalImageLogDuringRemoteMerge(log, remoteKeys));
    return dedupeGenerationLogs([...normalizedRemote, ...preservedLocal]);
}

export function mergeGenerationCategories(remoteCategories: GenerationCategory[], localCategories: GenerationCategory[]) {
    const byId = new Map<string, GenerationCategory>();
    [...remoteCategories, ...localCategories].forEach((category) => {
        if (category.id && category.name) byId.set(category.id, category);
    });
    return [...byId.values()].sort((a, b) => a.createdAt - b.createdAt);
}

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
    if (!visibleImages.length && log.status === "成功") {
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
    let resolvedStatus: GenerationLog["status"] = log.status || "成功";
    if (resolvedStatus === "成功") {
        const durableImages = visibleImages.filter((image) => isDurableGeneratedImage(image));
        if (visibleImages.length && !durableImages.length) {
            resolvedStatus = "失败";
            visibleImages = [];
        } else {
            visibleImages = durableImages;
        }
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
        successCount: resolvedStatus === "失败" && log.status === "成功" ? 0 : (log.successCount ?? log.imageCount ?? 0),
        failCount: resolvedStatus === "失败" && log.status === "成功" ? Math.max(1, log.failCount || 0) : log.failCount || 0,
        imageCount: resolvedStatus === "失败" && log.status === "成功" ? 0 : log.imageCount || log.successCount || 0,
        size: log.size || config.size || "",
        quality: log.quality || config.quality || "",
        status: resolvedStatus,
        images: visibleImages,
        thumbnails: visibleImages.map((image) => image.dataUrl),
        errors: resolvedStatus === "失败" && log.status === "成功" && !(log.errors || []).length ? ["生成图片没有可保存的引用"] : log.errors || [],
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

export function serializeLog(log: GenerationLog): GenerationLog {
    return {
        ...log,
        references: log.references.map((item) => ({ ...item, dataUrl: persistableImageUrl(item.dataUrl, item.storageKey) })),
        images: log.images.map((image) => ({ ...image, dataUrl: persistableImageUrl(image.dataUrl, image.storageKey) })),
        thumbnails: log.images.map((image) => persistableImageUrl(image.dataUrl, image.storageKey)),
    };
}

export function persistableImageUrl(dataUrl?: string, storageKey?: string) {
    if (storageKey) return "";
    if (!dataUrl?.startsWith("data:image/")) return dataUrl || "";
    return "";
}

export function normalizeLogConfig(log: Partial<GenerationLog>): GenerationLogConfig {
    const taskChannelId = imageTaskChannelId(log.task);
    return {
        channelMode: log.config?.channelMode || "remote",
        model: log.config?.model || log.model || "",
        imageModel: log.config?.imageModel || log.model || "",
        activeChannelId: taskChannelId || log.config?.activeChannelId || log.config?.imageChannelId || "",
        imageChannelId: taskChannelId || log.config?.imageChannelId || log.config?.activeChannelId || "",
        quality: log.config?.quality || log.quality || "",
        imageOutputFormat: log.config?.imageOutputFormat || "",
        size: log.config?.size || log.size || "",
        count: log.config?.count || String(log.imageCount || log.successCount || 1),
        apiMode: log.config?.apiMode || "images",
        streamImages: typeof log.config?.streamImages === "string" ? log.config.streamImages : log.config?.streamImages ? "1" : "",
        streamPartialImages: typeof log.config?.streamPartialImages === "string" ? log.config.streamPartialImages : "1",
        responseFormatB64Json: typeof log.config?.responseFormatB64Json === "string" ? log.config.responseFormatB64Json : log.config?.responseFormatB64Json === false ? "" : "1",
        codexCli: typeof log.config?.codexCli === "string" ? log.config.codexCli : log.config?.codexCli ? "1" : "",
    };
}

export function imageTaskChannelId(task?: CanvasImageTask | null) {
    return task?.userChannelId || task?.channelId || "";
}

export function resolveImageChannelId(config: AiConfig, model: string, ...preferredIds: Array<string | undefined>) {
    const channels = [...(config.publicChannels || []).map((channel) => ({ id: channel.id || "", models: channel.models || [] })), ...normalizeLocalChannels(config).map((channel) => ({ id: channel.id, models: channel.models }))];
    for (const id of preferredIds) {
        const channelId = (id || "").trim();
        if (channelId && channels.some((channel) => channel.id === channelId && channel.models.includes(model))) return channelId;
    }
    return channels.find((channel) => channel.models.includes(model))?.id || "";
}

export function buildGenerationLogConfig(config: AiConfig): GenerationLogConfig {
    const resolved = withResolvedChannelMode(config);
    return {
        channelMode: resolved.channelMode,
        model: config.model,
        imageModel: config.imageModel,
        activeChannelId: config.imageChannelId || config.activeChannelId,
        imageChannelId: config.imageChannelId,
        quality: config.quality,
        imageOutputFormat: config.imageOutputFormat || "",
        size: config.size,
        count: config.count,
        apiMode: config.apiMode,
        streamImages: config.streamImages,
        streamPartialImages: config.streamPartialImages,
        responseFormatB64Json: config.responseFormatB64Json,
        codexCli: config.codexCli,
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
        imageCount: status === "生成中" ? 0 : Number(logConfig.count) || successCount,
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
