import { workbenchLogRuntimeStatus } from "@/shared/lib/generation-task-status";
import { dedupeGenerationEntries, uniqueIdentityKeys } from "@/shared/lib/generation-history-core";
import { imageTaskMediaURLs, type CanvasImageTask } from "@/shared/api/image";
import type { ReferenceImage } from "@/shared/types/image";
import type { GenerationLog, GenerationResult } from "./image-workbench-types";

/** 图片生成历史合并与身份匹配纯函数：本地/远端记录统一去重、引用计数与持久化判定。 */
function generationLogStorageKeys(log: GenerationLog) {
    return [...log.images.map((image) => image.storageKey), ...log.references.filter(isDisposableReferenceFile).map((image) => image.storageKey)].filter((key): key is string => Boolean(key));
}

function referenceUsedByGeneration(reference: ReferenceImage, logs: GenerationLog[], results: GenerationResult[]) {
    if (!reference.storageKey) return false;
    return logs.some((log) => log.references.some((item) => item.storageKey === reference.storageKey)) || results.some((result) => result.references.some((item) => item.storageKey === reference.storageKey));
}

export function shouldDeleteReferenceFile(reference: ReferenceImage, logs: GenerationLog[], results: GenerationResult[]) {
    if (!reference.storageKey) return false;
    if (!isDisposableReferenceFile(reference)) return false;
    return !referenceUsedByGeneration(reference, logs, results);
}

function isDisposableReferenceFile(reference: ReferenceImage) {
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



function uniqueStrings(values: Array<string | undefined>) {
    return uniqueIdentityKeys(values);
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

function generationLogRank(log: GenerationLog) {
    const runtimeStatus = workbenchLogRuntimeStatus(log.status);
    return (runtimeStatus === "success" ? 1000 : runtimeStatus === "error" ? 700 : 0) + log.images.length * 100 + log.successCount * 20 + log.failCount * 10 + (log.task ? 5 : 0) + (imageTaskSourceId(log.task) === log.id ? 8 : 0);
}

function preferGenerationLog(next: GenerationLog, current: GenerationLog) {
    const nextSourceId = imageTaskSourceId(next.task);
    const currentSourceId = imageTaskSourceId(current.task);
    if (current.id && nextSourceId === current.id) return false;
    if (next.id && currentSourceId === next.id) return true;
    const nextRank = generationLogRank(next);
    const currentRank = generationLogRank(current);
    if (nextRank !== currentRank) return nextRank > currentRank;
    return next.createdAt >= current.createdAt;
}

function mergeLogIdentityData(primary: GenerationLog, duplicate: GenerationLog) {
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
    return dedupeGenerationEntries({
        entries: logs,
        identityKeys: imageLogIdentityKeys,
        preferIncoming: preferGenerationLog,
        merge: mergeLogIdentityData,
        sort: (a, b) => b.createdAt - a.createdAt,
    });
}

function generationResultRank(result: GenerationResult) {
    return (result.status === "success" ? 1000 : result.status === "failed" ? 700 : 0) + (result.image ? 100 : 0) + (result.task ? 5 : 0) + (imageTaskSourceId(result.task) === result.id ? 8 : 0);
}

function dedupeGenerationResults(results: GenerationResult[]) {
    return dedupeGenerationEntries({
        entries: results,
        identityKeys: imageResultIdentityKeys,
        preferIncoming: (incoming, current) => {
            const resultSourceId = imageTaskSourceId(incoming.task);
            const currentSourceId = imageTaskSourceId(current.task);
            if (current.id && resultSourceId === current.id) return false;
            if (incoming.id && currentSourceId === incoming.id) return true;
            return generationResultRank(incoming) >= generationResultRank(current);
        },
        merge: (primary) => primary,
    });
}

function createResultFromImageLog(log: GenerationLog, status: GenerationResult["status"]): GenerationResult {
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


export function isDurableGeneratedImage(image: { dataUrl?: string; storageKey?: string }) {
    const key = image.storageKey?.trim() || "";
    const url = (image.dataUrl || "").trim();
    if (key.startsWith("image:")) return false;
    if (key.startsWith("file:") || key.startsWith("resource:") || key.startsWith("comfy:")) return true;
    if (url.startsWith("data:") || url.startsWith("blob:")) return false;
    if (!key && !url) return false;
    return true;
}

