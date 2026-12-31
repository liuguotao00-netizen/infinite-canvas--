import { nanoid } from "nanoid";

import { formatWorkbenchErrorDiagnostics } from "@/shared/lib/workbench-error";
import {
    dedupeGenerationEntries,
    mergeRemoteLocalGenerationHistory,
    persistStoredGenerationHistory,
    replaceStoredGenerationHistory,
    uniqueIdentityKeys,
} from "@/shared/lib/generation-history-core";
import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";



import { VideoRequestError, videoTaskErrorMessage, videoTaskMediaURL, type VideoResponse } from "@/shared/api/video";
import { isRetryableWorkflowError, isWorkflowTaskId } from "@/shared/api/workflow-generation";

import { type AiConfig } from "@/shared/lib/model-config-pure";
import { filterTombstonedGenerationHistory, isGenerationHistoryTombstoned } from "@/shared/lib/generation-history-tombstones";
import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus, workbenchLogPollableStatus, workbenchLogRuntimeStatus, workbenchLogStoppedStatus, workbenchLogStoppingStatus } from "@/shared/lib/generation-task-status";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";

import type { GeneratedVideo, GenerationLog, GenerationResult } from "./video-workbench-types";
import { createDeliveryReceipt } from "@/shared/lib/delivery-receipt";

import { createResultFromLog, buildDisplayConfig, logStore } from "./video-history-base";
import { parseBackendVideoRequest, videoTaskChannelId, buildVideoConfig } from "./video-history-config";
import { parseTaskTimestamp } from "./video-history-parse";
import { serializeLog, normalizeLogsSafely } from "./video-history-normalize";

/** 视频历史身份匹配、去重合并、后端任务转换与失败恢复判定。 */
export async function replaceStoredVideoHistory(logs: GenerationLog[]) {
    await replaceStoredGenerationHistory({
        store: logStore,
        entries: logs,
        keyOf: (log) => log.id,
        serialize: serializeLog,
        strategy: "prune",
    });
}

export async function persistStoredVideoLogs(logs: GenerationLog[]) {
    await persistStoredGenerationHistory({
        store: logStore,
        entries: logs,
        keyOf: (log) => log.id,
        serialize: serializeLog,
    });
}

export async function mergeVideoLogs(remoteLogs: GenerationLog[], localLogs: GenerationLog[], catalog?: AiConfig) {
    const normalizedRemote = (await normalizeLogsSafely(remoteLogs, catalog)).filter(shouldSyncVideoLog);
    const normalizedLocal = await normalizeLogsSafely(localLogs, catalog);
    const merged = await mergeRemoteLocalGenerationHistory({
        remoteLogs: normalizedRemote,
        localLogs: normalizedLocal,
        normalize: async (log) => log,
        identityKeys: videoLogIdentityKeys,
        shouldPreserveLocal: shouldPreserveLocalLogDuringRemoteMerge,
        dedupe: dedupeVideoLogs,
    });
    return filterTombstonedGenerationHistory(merged, videoLogDeleteKeys);
}

function shouldPreserveLocalLogDuringRemoteMerge(log: GenerationLog, remoteKeys: Set<string>) {
    if (workbenchLogStoppedStatus(log.status)) return true;
    if (!isLocalClientVideoLog(log) && !(workbenchLogPollableStatus(log.status) && !log.video)) return false;
    const keys = videoLogIdentityKeys(log);
    return !keys.length || !keys.some((key) => remoteKeys.has(key));
}

export function shouldSyncVideoLog(log: GenerationLog) {
    return Boolean(log.taskBackend) || !isLocalClientVideoLog(log);
}

export function dedupeVideoLogs(logs: GenerationLog[]) {
    return dedupeGenerationEntries({
        entries: logs,
        identityKeys: (log) => [log.id, ...videoLogIdentityKeys(log)],
        preferIncoming: shouldPreferVideoLog,
        merge: mergeDuplicateVideoLog,
        sort: (a, b) => (b.createdAt || 0) - (a.createdAt || 0),
    });
}

function mergeDuplicateVideoLog(existing: GenerationLog, incoming: GenerationLog) {
    const preferred = shouldPreferVideoLog(incoming, existing) ? incoming : existing;
    if (workbenchLogStoppedStatus(preferred.status)) return preferred;
    const fallback = preferred === incoming ? existing : incoming;
    const task = preferred.task && !isLocalClientVideoTask(preferred.task) ? preferred.task : fallback.task || preferred.task;
    return {
        ...fallback,
        ...preferred,
        prompt: preferred.prompt || fallback.prompt,
        title: preferred.title || fallback.title,
        references: preferred.references?.length ? preferred.references : fallback.references,
        firstFrame: preferred.firstFrame || fallback.firstFrame,
        lastFrame: preferred.lastFrame || fallback.lastFrame,
        videoReferences: preferred.videoReferences?.length ? preferred.videoReferences : fallback.videoReferences,
        audioReferences: preferred.audioReferences?.length ? preferred.audioReferences : fallback.audioReferences,
        task: task ? { ...task, draft: task.draft ?? preferred.task?.draft ?? fallback.task?.draft } : undefined,
        requestBody: preferred.requestBody || fallback.requestBody,
        video: preferred.video || fallback.video,
        error: preferred.error || fallback.error,
        errorDiagnostics: preferred.errorDiagnostics || fallback.errorDiagnostics,
        durationMs: Math.max(preferred.durationMs || 0, fallback.durationMs || 0),
        lastPolledAt: Math.max(preferred.lastPolledAt || 0, fallback.lastPolledAt || 0) || undefined,
    };
}

function shouldPreferVideoLog(next: GenerationLog, current: GenerationLog) {
    const nextScore = videoLogScore(next);
    const currentScore = videoLogScore(current);
    if (nextScore !== currentScore) return nextScore > currentScore;
    return (next.createdAt || 0) >= (current.createdAt || 0);
}

export function mergeBackendVideoTasks(localLogs: GenerationLog[], tasks: VideoResponse[], fallbackConfig: AiConfig) {
    const visibleLogs = filterTombstonedGenerationHistory(localLogs, videoLogDeleteKeys);
    const byKey = new Map<string, GenerationLog>();
    for (const log of visibleLogs) {
        byKey.set(log.id, log);
        for (const key of videoLogBackendMergeKeys(log)) byKey.set(key, log);
    }
    const merged = [...visibleLogs];
    for (const task of tasks) {
        if (isGenerationHistoryTombstoned(videoTaskIdentityKeys(task))) continue;
        const incoming = backendTaskToLog(task, fallbackConfig);
        const taskKeys = videoTaskIdentityKeys(task);
        const matchedByTaskKey = taskKeys.map((key) => byKey.get(key)).find(Boolean);
        const matchedBySourceId = task.sourceId ? byKey.get(task.sourceId) : undefined;
        // 优先按服务端任务键匹配；按 sourceId 兜底时严禁把升成片新任务误合并到已绑定原样片的旧日志。
        const canMatchSourceId = Boolean(
            matchedBySourceId &&
                (!hasBackendVideoTaskBinding(matchedBySourceId.task) ||
                    videoTaskIdentityKeys(matchedBySourceId.task).some((key) => taskKeys.includes(key))),
        );
        const existing = matchedByTaskKey || (canMatchSourceId ? matchedBySourceId : undefined);
        const nextLog = mergeBackendTaskIntoLog(existing, incoming, incoming.task || task);
        if (existing) {
            const index = merged.findIndex((item) => item.id === existing.id);
            if (index >= 0) merged[index] = nextLog;
        } else {
            merged.push(nextLog);
        }
        for (const key of videoLogIdentityKeys(nextLog)) byKey.set(key, nextLog);
    }
    return sortVideoLogs(merged);
}

function videoLogBackendMergeKeys(log: GenerationLog) {
    const keys = videoLogIdentityKeys(log);
    if (isLocalClientVideoLog(log)) {
        [log.task?.id].forEach((id) => {
            if (isClientVideoTaskId(id)) keys.push(id);
        });
    }
    return Array.from(new Set(keys.filter((key): key is string => Boolean(key))));
}

function backendTaskToLog(task: VideoResponse, fallbackConfig: AiConfig): GenerationLog {
    const request = parseBackendVideoRequest(task.inputJson, task);
    const model = task.model || request.model || fallbackConfig.videoModel || fallbackConfig.model || "";
    const taskChannelId = videoTaskChannelId(task);
    const config = buildVideoConfig(
        {
            ...fallbackConfig,
            model,
            videoModel: model,
            activeChannelId: taskChannelId || fallbackConfig.activeChannelId,
            videoChannelId: taskChannelId || fallbackConfig.videoChannelId,
            size: task.size || request.size || fallbackConfig.size,
            vquality: request.vquality || fallbackConfig.vquality,
            videoSeconds: task.videoSeconds || request.videoSeconds || fallbackConfig.videoSeconds,
            videoMode: request.videoMode || fallbackConfig.videoMode,
            videoNegativePrompt: request.negativePrompt || fallbackConfig.videoNegativePrompt,
            videoPromptExtend: request.promptExtend || fallbackConfig.videoPromptExtend,
            videoOutputFormat: request.outputFormat || fallbackConfig.videoOutputFormat,
            videoCameraFixed: request.cameraFixed || fallbackConfig.videoCameraFixed,
            videoReturnLastFrame: request.returnLastFrame || fallbackConfig.videoReturnLastFrame,
            videoCharacterOrientation: request.characterOrientation || fallbackConfig.videoCharacterOrientation,
            videoMultiShot: request.multiShot || fallbackConfig.videoMultiShot,
            videoShotType: request.shotType || fallbackConfig.videoShotType,
            videoMultiPrompt: request.multiPrompt.length ? request.multiPrompt : fallbackConfig.videoMultiPrompt,
            videoElementList: request.elementList.length ? request.elementList : fallbackConfig.videoElementList,
        },
        model,
    );
    const supportsDraft = videoSupportsDraftFinalize(
        catalogVideoCapability(fallbackConfig, model, taskChannelId || fallbackConfig.videoChannelId),
    );
    let resolvedDraft: boolean | undefined = task.draft;
    if (supportsDraft) {
        if (request.sourceDraftId) {
            resolvedDraft = false;
        } else if (request.draft) {
            resolvedDraft = true;
        } else if (task.draft !== undefined) {
            resolvedDraft = task.draft;
        }
        if (resolvedDraft === true) config.videoMode = "draft";
        else if (resolvedDraft === false && config.videoMode === "draft") config.videoMode = "";
    } else if (task.draft !== undefined) {
        resolvedDraft = false;
    }
    const normalizedTask: VideoResponse =
        resolvedDraft !== undefined ? { ...task, draft: resolvedDraft } : { ...task };
    const prompt = request.prompt || task.prompt || "";
    const createdAt = parseTaskTimestamp(task.createdAt) || Date.now();
    const status = isFailedVideoTask(normalizedTask) ? "失败" : isCompletedVideoTask(normalizedTask) ? "成功" : "生成中";
    const durationMs = Math.max(0, Date.now() - createdAt);
    const video = workbenchLogRuntimeStatus(status) === "success" && videoTaskMediaURL(normalizedTask) ? videoFromTaskResponse(normalizedTask, durationMs) : undefined;
    const workflowTask = isWorkflowTaskId(normalizedTask.id);
    return {
        id: `backend-${videoTaskIdentityKeys(normalizedTask)[0] || nanoid()}`,
        createdAt,
        title: (prompt || model || "视频任务").slice(0, 12) || "视频任务",
        prompt,
        time: new Date(createdAt).toLocaleString("zh-CN", { hour12: false }),
        model,
        config: buildDisplayConfig(config, model),
        taskBackend: workflowTask ? "workflow" : "account",
        references: [],
        firstFrame: null,
        lastFrame: null,
        videoReferences: [],
        audioReferences: [],
        durationMs,
        status,
        task: normalizedTask,
        ...(task.inputJson ? { requestBody: task.inputJson } : {}),
        video,
        error: workbenchLogRuntimeStatus(status) === "error" ? videoTaskErrorMessage(normalizedTask) || "视频生成失败" : undefined,
        errorDiagnostics: workbenchLogRuntimeStatus(status) === "error" ? formatWorkbenchErrorDiagnostics(new VideoRequestError(videoTaskErrorMessage(normalizedTask) || "视频生成失败", normalizedTask)) : undefined,
        lastPolledAt: Date.now(),
    };
}

function mergeBackendTaskIntoLog(existing: GenerationLog | undefined, incoming: GenerationLog, task: VideoResponse): GenerationLog {
    if (!existing) return incoming;
    if (workbenchLogStoppedStatus(existing.status)) return existing;
    const durationMs = Math.max(existing.durationMs || 0, incoming.durationMs || 0);
    const existingRequest = existing.requestBody ? parseBackendVideoRequest(existing.requestBody, existing.task) : null;
    const existingConfirmedDraft =
        existing.task?.draft === true ||
        (existing.task?.draft !== false && Boolean(existingRequest?.draft && !existingRequest?.sourceDraftId));
    const incomingDraft = incoming.task?.draft ?? task.draft;
    const resolvedDraft =
        incomingDraft === true
            ? true
            : existingConfirmedDraft
              ? true
              : incomingDraft !== undefined
                ? incomingDraft
                : existing.task?.draft;
    const mergedTask: VideoResponse =
        resolvedDraft !== undefined ? { ...task, draft: resolvedDraft } : { ...task };
    const baseConfig = {
        ...existing.config,
        videoChannelId: incoming.config.videoChannelId || existing.config.videoChannelId,
        activeChannelId: incoming.config.activeChannelId || existing.config.activeChannelId,
        ...(resolvedDraft === true ? { videoMode: "draft" } : {}),
    };
    const base = {
        ...existing,
        taskBackend: existing.taskBackend || incoming.taskBackend,
        task: mergedTask,
        requestBody: existing.requestBody || incoming.requestBody,
        config: baseConfig,
        durationMs,
        lastPolledAt: Date.now(),
    };
    if (workbenchLogRuntimeStatus(existing.status) === "success" || existing.video) {
        return { ...base, status: "成功", video: existing.video || incoming.video, error: undefined, errorDiagnostics: undefined };
    }
    if (workbenchLogRuntimeStatus(incoming.status) === "error") {
        return { ...base, status: "失败", error: incoming.error, errorDiagnostics: incoming.errorDiagnostics };
    }
    if (workbenchLogRuntimeStatus(incoming.status) === "success" && incoming.video) {
        return { ...base, status: "成功", video: existing.video || incoming.video, error: undefined, errorDiagnostics: undefined };
    }
    return { ...base, status: "生成中", error: undefined, errorDiagnostics: undefined };
}



export function isClientVideoTaskId(id?: string | null): id is string {
    return typeof id === "string" && id.startsWith("client_video_task_");
}

export function videoTaskIdentityKeys(task?: VideoResponse | null) {
    const allowClientTaskId = hasBackendVideoTaskBinding(task);
    const normalizeTaskKey = (key?: string | null) => {
        const value = typeof key === "string" ? key.trim() : "";
        return value && (allowClientTaskId || !isClientVideoTaskId(value)) ? value : "";
    };
    return uniqueIdentityKeys([normalizeTaskKey(task?.id), normalizeTaskKey(task?.providerRequestId)]);
}

function hasBackendVideoTaskBinding(task?: VideoResponse | null) {
    if (!task) return false;
    const providerId = typeof task.providerRequestId === "string" ? task.providerRequestId.trim() : "";
    return Boolean((providerId && !isClientVideoTaskId(providerId)) || videoTaskMediaURL(task) || (task.id && !isClientVideoTaskId(task.id)));
}

export function isLocalClientVideoTask(task?: VideoResponse | null) {
    return Boolean(task && isClientVideoTaskId(task.id) && !hasBackendVideoTaskBinding(task));
}

export function isLocalClientVideoLog(log: GenerationLog) {
    return isLocalClientVideoTask(log.task);
}

export function videoLogIdentityKeys(log: GenerationLog) {
    return videoTaskIdentityKeys(log.task);
}

export function videoResultIdentityKeys(result: GenerationResult) {
    return videoTaskIdentityKeys(result.task);
}

export function videoLogDeleteKeys(log: GenerationLog) {
    return uniqueIdentityKeys([log.id, log.task?.id, log.task?.providerRequestId]);
}

function videoLogScore(log: GenerationLog) {
    return (log.status === "已停止" ? 30 : workbenchLogStoppingStatus(log.status) ? 20 : workbenchLogRuntimeStatus(log.status) === "success" ? 4 : 0) + (log.video ? 4 : 0) + (log.video?.storageKey ? 2 : 0) + (log.task && !isLocalClientVideoTask(log.task) ? 2 : 0) + (log.errorDiagnostics ? 1 : 0);
}

export function referenceUsedByGeneration(reference: ReferenceImage, logs: GenerationLog[], results: GenerationResult[]) {
    if (!reference.storageKey) return false;
    return (
        logs.some((log) => [log.firstFrame, log.lastFrame, ...log.references].some((item) => item?.storageKey === reference.storageKey)) ||
        results.some((result) => [result.firstFrame, result.lastFrame, ...result.references].some((item) => item?.storageKey === reference.storageKey))
    );
}

export function mediaReferenceUsedByGeneration(storageKey: string, logs: GenerationLog[], results: GenerationResult[]) {
    return (
        logs.some((log) => [...log.videoReferences, ...log.audioReferences].some((item) => item.storageKey === storageKey)) || results.some((result) => [...result.videoReferences, ...result.audioReferences].some((item) => item.storageKey === storageKey))
    );
}

function generationLogStorageKeys(log: GenerationLog) {
    return {
        media: [log.video?.storageKey, ...log.videoReferences.map((item) => item.storageKey), ...log.audioReferences.map((item) => item.storageKey)].filter((key): key is string => Boolean(key)),
        images: [log.firstFrame?.storageKey, log.lastFrame?.storageKey, ...log.references.map((image) => image.storageKey)].filter((key): key is string => Boolean(key)),
    };
}

export function disposableLogStorageKeys(deletedLogs: GenerationLog[], remainingLogs: GenerationLog[], currentReferences: ReferenceImage[], currentMediaReferences: Array<ReferenceVideo | ReferenceAudio>, results: GenerationResult[]) {
    const deleted = deletedLogs.reduce(
        (keys, log) => {
            const next = generationLogStorageKeys(log);
            next.media.forEach((key) => keys.media.add(key));
            next.images.forEach((key) => keys.images.add(key));
            return keys;
        },
        { media: new Set<string>(), images: new Set<string>() },
    );
    const retained = remainingLogs.reduce(
        (keys, log) => {
            const next = generationLogStorageKeys(log);
            next.media.forEach((key) => keys.media.add(key));
            next.images.forEach((key) => keys.images.add(key));
            return keys;
        },
        { media: new Set<string>(), images: new Set<string>() },
    );
    currentReferences.forEach((reference) => {
        if (reference.storageKey) retained.images.add(reference.storageKey);
    });
    currentMediaReferences.forEach((reference) => {
        if (reference.storageKey) retained.media.add(reference.storageKey);
    });
    results.forEach((result) => {
        if (result.video?.storageKey) retained.media.add(result.video.storageKey);
        [...result.videoReferences, ...result.audioReferences].forEach((reference) => {
            if (reference.storageKey) retained.media.add(reference.storageKey);
        });
        [result.firstFrame, result.lastFrame, ...result.references].forEach((reference) => {
            if (reference?.storageKey) retained.images.add(reference.storageKey);
        });
    });
    return { media: [...deleted.media].filter((key) => !retained.media.has(key)), images: [...deleted.images].filter((key) => !retained.images.has(key)) };
}

export function updateResultByLogId(results: GenerationResult[], logId: string, next: Partial<GenerationResult>) {
    return results.map((item) => {
        if (item.taskLogId !== logId && item.id !== logId) return item;
        if ((item.status === "stopping" || item.status === "stopped") && next.status !== "stopping" && next.status !== "stopped") return item;
        return { ...item, ...next };
    });
}

export function mergePendingLogResults(results: GenerationResult[], logs: GenerationLog[]) {
    const updatedResults = results.map((result) => {
        const log = findMatchingPendingLogForResult(result, logs);
        if (!log || result.status === "stopped" || (result.status === "stopping" && !workbenchLogStoppingStatus(log.status))) return result;
        return {
            ...result,
            status: workbenchLogStoppingStatus(log.status) ? ("stopping" as const) : result.status,
            taskLogId: log.id,
            task: log.task,
            progress: log.task?.progress ?? result.progress,
            durationMs: log.durationMs || result.durationMs,
            lastPolledAt: log.lastPolledAt || result.lastPolledAt,
        };
    });
    const existingLogIds = new Set(updatedResults.flatMap((item) => [item.taskLogId, item.id]).filter((id): id is string => Boolean(id)));
    const existingTaskKeys = new Set(updatedResults.flatMap(videoResultIdentityKeys));
    const pendingResults = logs.filter((log) => !existingLogIds.has(log.id) && !videoLogIdentityKeys(log).some((key) => existingTaskKeys.has(key))).map((log) => createResultFromLog(log, workbenchLogStoppingStatus(log.status) ? "stopping" : "pending"));
    return pendingResults.length ? sortVideoResults([...pendingResults, ...updatedResults]) : sortVideoResults(updatedResults);
}

function findMatchingPendingLogForResult(result: GenerationResult, logs: GenerationLog[]) {
    const resultKeys = new Set(videoResultIdentityKeys(result));
    return logs.find((log) => log.id === result.taskLogId || log.id === result.id || videoLogIdentityKeys(log).some((key) => resultKeys.has(key)));
}

export function sortVideoResults(results: GenerationResult[]) {
    return [...results].sort((a, b) => b.createdAt - a.createdAt);
}

export function sortVideoLogs(logs: GenerationLog[]) {
    return [...logs].sort((a, b) => b.createdAt - a.createdAt);
}

export function videoFromTaskResponse(task: VideoResponse, durationMs: number): GeneratedVideo {
    const size = parseTaskVideoSize((task as Record<string, unknown>).size);
    const id = task.id || nanoid();
    const url = videoTaskMediaURL(task);
    const storageKey = task.storageKey || "";
    return {
        id,
        url,
        storageKey,
        durationMs,
        width: size.width,
        height: size.height,
        bytes: 0,
        mimeType: "video/mp4",
        deliveryReceipt: createDeliveryReceipt({
            sourceKind: "task",
            taskId: task.id || id,
            outputIndex: 0,
            targetNodeId: `workbench:video:${id}`,
            intent: "asset-only",
            resourceKey: storageKey || url,
        }),
    };
}

function parseTaskVideoSize(value: unknown) {
    const match = typeof value === "string" ? value.match(/^(\d+)x(\d+)$/) : null;
    return { width: match ? Number(match[1]) : 1280, height: match ? Number(match[2]) : 720 };
}

export function isCompletedVideoTask(task: VideoResponse) {
    return generationTaskCompletedStatus(task.status);
}

export function isFailedVideoTask(task: VideoResponse) {
    return generationTaskFailedStatus(task.status);
}

export function isTransientVideoPollError(error: unknown) {
    if (isRetryableWorkflowError(error)) return true;
    const status = (error as { status?: number; response?: { status?: number } } | null)?.status ?? (error as { response?: { status?: number } } | null)?.response?.status;
    if (typeof status === "number") return status === 408 || status === 429 || status >= 500;
    return error instanceof Error && error.name !== "AbortError";
}

export function isRecoverableBackendVideoTask(task: VideoResponse) {
    return !isCompletedVideoTask(task) && !isFailedVideoTask(task) && !generationTaskStoppedStatus(task.status);
}

