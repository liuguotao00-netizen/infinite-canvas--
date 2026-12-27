import PQueue from "p-queue";
import type { CanvasImageTask } from "@/shared/api/image";
import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";

import { generationFromLog } from "@/shared/lib/asset-generation";
import { generationTaskCompletedStatus, generationTaskFailedStatus, workbenchLogPollableStatus } from "@/shared/lib/generation-task-status";
import { useGenerationRuntime } from "@/shared/hooks/use-generation-runtime";
import { deleteImageGenerationLogs } from "@/shared/api/generation-logs";
import { deleteCanvasImageTask, imageTaskMediaURLs } from "@/shared/api/image";
import { batchCanvasImageTaskStatus, materializeImageOutputs } from "@/shared/runtime-bridge";
import { generationMediaItem, stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task";
import { comfyOutputStorageKey, getWorkflowTask, isRetryableWorkflowError } from "@/shared/api/workflow-generation";
import { deleteImagePreviews, deleteStoredImages } from "@/shared/media/image-storage";
import { confirmHideTasksAndDeleteHistory } from "@/shared/lib/generation-history-hide";
import { ensureGenerationHistoryTombstonesLoaded, isGenerationHistoryTombstoned, writeGenerationHistoryTombstones } from "@/shared/lib/generation-history-tombstones";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { ReferenceImage } from "@/shared/types/image";
import type { GenerationCategory, GenerationLog, GenerationResult, WorkflowPollContext } from "@/features/workbench/services/generation-history/image-workbench-types";
import {
    canvasImageTaskDeleteId,
    dedupeGenerationLogs,
    disposableLogStorageKeys,
    generationLogRejectsDurableSuccess,
    IMAGE_TASK_POLL_INTERVAL_MS,
    imageLogFromTask,
    imageLogIdentityKeys,
    imageLogsFromTask,
    imageLogTaskId,
    imageLogUsesWorkflow,
    imageResultMatchesLog,
    logStore,
    mergePendingLogResults,
    readStoredLogs,
    serializeLog,
    updateResultByLogId,
} from "@/features/workbench/services/generation-history/image-history";
import { loadAccountImageHistory as loadAccountImageHistoryFromServer, persistAccountImageHistory, syncBackendImageTasks as syncBackendImageTasksFromServer } from "@/features/workbench/services/generation-history/image-history-sync";
import type { AiConfig } from "@/shared/lib/model-config-pure";

type MessageApi = {
    success: (content: string) => void;
    error: (content: string) => void;
    warning: (content: string) => void;
};

type ModalApi = {
    confirm: (config: Record<string, unknown>) => void;
};

/** 生图历史：本地/账号同步、任务轮询、保存与删除。 */
export function useImageHistoryActions({
    effectiveConfigRef,
    token,
    userId,
    isUserReady,
    pendingCount,
    logs,
    setLogs,
    setResults,
    setReferences,
    categories,
    setCategories,
    selectedLogIds,
    previewLog,
    setPreviewLog,
    setSelectedLogIds,
    message,
    modal,
}: {
    effectiveConfigRef: { current: AiConfig };
    token: string;
    userId: string;
    isUserReady: boolean;
    pendingCount: number;
    logs: GenerationLog[];
    setLogs: Dispatch<SetStateAction<GenerationLog[]>>;
    setResults: Dispatch<SetStateAction<GenerationResult[]>>;
    setReferences: Dispatch<SetStateAction<ReferenceImage[]>>;
    categories: GenerationCategory[];
    setCategories: Dispatch<SetStateAction<GenerationCategory[]>>;
    selectedLogIds: string[];
    previewLog: GenerationLog | null;
    setPreviewLog: (log: GenerationLog | null) => void;
    setSelectedLogIds: Dispatch<SetStateAction<string[]>>;
    message: MessageApi;
    modal: ModalApi;
}) {
    const [now, setNow] = useState(Date.now());
    // 日志保存使用 p-queue（并发 1）串行写入，替代手写 Promise 尾链。
    const saveLogQueueRef = useRef(new PQueue({ concurrency: 1 }));
    // 与画布共享的唯一生成任务状态机：版本登记 + 成功落盘 ACK + 失败/取消结算 + 轮询占位。
    const generationRuntime = useGenerationRuntime();
    const pollContextRef = useRef<WorkflowPollContext | null>(null);
    const logsRef = useRef<GenerationLog[]>([]);
    const imageTaskConfig = () => effectiveConfigRef.current;

    const persistImageHistory = async (nextLogs: GenerationLog[], _nextCategories?: GenerationCategory[]) => {
        if (!token) return;
        await persistAccountImageHistory(nextLogs);
    };

    const refreshLogs = async () => {
        const nextLogs = await readStoredLogs();
        setLogs(nextLogs);
        return nextLogs;
    };

    const loadAccountImageHistory = async () => {
        const result = await loadAccountImageHistoryFromServer();
        if (!result) return undefined;
        setCategories(result.categories);
        setLogs(result.logs);
        return result.logs;
    };

    const syncBackendImageTasks = async (baseLogs?: GenerationLog[]) => {
        if (!token) return baseLogs || logsRef.current;
        const result = await syncBackendImageTasksFromServer({ config: imageTaskConfig(), baseLogs, fallbackLogs: logsRef.current });
        if (!result) return baseLogs || logsRef.current;
        setLogs(result.mergedLogs);
        setResults((value) => mergePendingLogResults(value, result.recoveredLogs));
        return result.mergedLogs;
    };

    const saveLog = async (log: GenerationLog, active: () => boolean = () => true) => {
        if (!active()) return;
        if (generationLogRejectsDurableSuccess(log)) throw new Error("生成图片没有可保存的引用");
        const persistedLog = log;
        if (!active()) return;
        await saveLogQueueRef.current.add(async () => {
            if (!active()) return;
            const storedLogs = await readStoredLogs();
            if (!active()) return;
            const keys = new Set(imageLogIdentityKeys(log));
            const duplicateLogs = storedLogs.filter((item) => item.id !== log.id && imageLogIdentityKeys(item).some((key) => keys.has(key)));
            const nextLogs = dedupeGenerationLogs([persistedLog, ...storedLogs.filter((item) => item.id !== log.id)]);
            if (!active()) return;
            setLogs(nextLogs);
            await Promise.all(duplicateLogs.map((item) => logStore.removeItem(item.id)));
            if (!active()) return;
            await logStore.setItem(log.id, serializeLog(persistedLog));
            if (!active()) return;
            await persistImageHistory([persistedLog], categories);
        });
    };

    const pollImageTaskLogsOnce = async (pendingLogs: GenerationLog[], context: WorkflowPollContext) => {
        const runtime = generationRuntime;
        const runtimeKeyOf = (log: GenerationLog) => `workbench:image:${context.token}:${log.id}`;
        const claimed = pendingLogs
            .map((log) => ({ log, controller: runtime.claimPoll(runtimeKeyOf(log), context.signal) }))
            .filter((item): item is { log: GenerationLog; controller: AbortController } => item.controller !== null);
        if (!claimed.length) return;
        const pollLogs = claimed.map((item) => item.log);
        const signalByLog = new Map(claimed.map((item) => [item.log.id, AbortSignal.any([context.signal, item.controller.signal])]));
        const active = () => !context.signal.aborted && (useUserStore.getState().user?.id ?? "") === context.token;
        const ids = pollLogs.map(imageLogTaskId).filter(Boolean);
        if (!ids.length) {
            claimed.forEach((item) => runtime.releasePoll(runtimeKeyOf(item.log), item.controller));
            return;
        }
        const runtimeEntries = new Map(pollLogs.map((log) => {
            const taskId = imageLogTaskId(log);
            const key = runtimeKeyOf(log);
            return [log.id, { key, taskId, entry: runtime.track(key, taskId) }] as const;
        }));
        const pending = pollLogs;
        try {
            const normalLogs = pending.filter((log) => !imageLogUsesWorkflow(log));
            const normalLogById = new Map(normalLogs.map((log) => [imageLogTaskId(log), log]));
            const normalTasks = normalLogs.length
                ? await batchCanvasImageTaskStatus(imageTaskConfig(), normalLogs.map(imageLogTaskId), (taskId) => {
                      const log = normalLogById.get(taskId);
                      return log ? generationFromLog({ ...log, durationMs: Date.now() - log.createdAt }) : undefined;
                  })
                : [];
            const workflowTasks = await Promise.all(
                pending.filter(imageLogUsesWorkflow).map(async (log): Promise<CanvasImageTask | null> => {
                    if (!context.token) return { ...log.task!, status: "running" };
                    if (!active()) return null;
                    try {
                        const current = await getWorkflowTask(imageLogTaskId(log), signalByLog.get(log.id) || context.signal);
                        if (!active()) return null;
                        if (current.status === "succeeded") {
                            if (!current.urls?.length) return { ...log.task!, id: current.id, status: "failed", progress: 100, error: { message: "工作流完成但没有返回图片" } };
                            const stored = await materializeImageOutputs({
                                taskId: current.id,
                                generation: generationFromLog({ ...log, durationMs: Date.now() - log.createdAt }),
                                outputs: current.urls.map((url, outputIndex) => {
                                    const storageKey = comfyOutputStorageKey(url);
                                    return { outputIndex, providerArtifactRef: storageKey || undefined, storageKey: storageKey || undefined, url };
                                }),
                            });
                            if (!active()) return null;
                            const outputs = stored.map((image, outputIndex) => ({
                                outputIndex,
                                mediaType: "image" as const,
                                providerArtifactRef: image.storageKey,
                                materializedAssetId: image.assetId,
                            }));
                            return {
                                ...log.task!,
                                id: current.id,
                                status: "completed",
                                progress: 100,
                                url: stored[0]?.url || "",
                                imageStorage: stored,
                                storageKey: stored[0]?.storageKey,
                                mimeType: stored[0]?.mimeType,
                                bytes: stored[0]?.bytes,
                                width: stored[0]?.width,
                                height: stored[0]?.height,
                                outputs,
                                resultJson: stringifyGenerationResultJson({
                                    mode: "image",
                                    media: stored.map((item) => generationMediaItem("image", item)),
                                }),
                            };
                        }
                        return { ...log.task!, id: current.id, status: current.status, progress: current.progress, error: current.error ? { message: current.error } : undefined };
                    } catch (error) {
                        if (!active() || (error instanceof Error && error.name === "AbortError")) return null;
                        message.error(error instanceof Error ? error.message : "查询工作流任务失败");
                        return { ...log.task!, status: isRetryableWorkflowError(error) ? "running" : "failed", error: { message: error instanceof Error ? error.message : "查询工作流任务失败" } };
                    }
                }),
            );
            const tasks = [...normalTasks, ...workflowTasks.filter((task): task is CanvasImageTask => task !== null)];
            const taskById = new Map(tasks.map((task) => [task.id, task]));
            await Promise.all(
                pending.map(async (log) => {
                    const logActive = () => !imageLogUsesWorkflow(log) || active();
                    if (!logActive()) return;
                    const task = taskById.get(imageLogTaskId(log));
                    const runtimeEntry = runtimeEntries.get(log.id)!;
                    if (!task) {
                        const nextLog = { ...log, status: "失败" as const, durationMs: Date.now() - log.createdAt, failCount: 1, errors: ["图片任务不存在或未创建成功"], errorDetails: ["后端没有找到对应的图片任务"], lastPolledAt: Date.now() };
                        await runtime.complete({
                            key: runtimeEntry.key,
                            version: runtimeEntry.entry.version,
                            taskId: runtimeEntry.taskId,
                            result: { id: runtimeEntry.taskId, status: "failed", error: { message: "图片任务不存在或未创建成功" } },
                            status: (result) => result.status,
                            apply: async () => {
                                await saveLog(nextLog, logActive);
                                if (!logActive()) return;
                                setResults((value) => updateResultByLogId(value, log.id, { status: "failed", error: nextLog.errors[0], durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
                            },
                        });
                        return;
                    }
                    if (imageTaskMediaURLs(task).length > 1) {
                        const nextLogs = imageLogsFromTask(log, task);
                        await runtime.complete({
                            key: runtimeEntry.key,
                            version: runtimeEntry.entry.version,
                            taskId: task.id,
                            result: task,
                            status: () => "succeeded",
                            effectKey: `${task.id}:${log.id}`,
                            apply: async () => {
                                await Promise.all(nextLogs.map((nextLog) => saveLog(nextLog, logActive)));
                                if (!logActive()) return;
                                setResults((value) => value.filter((item) => !imageResultMatchesLog(item, nextLogs[0])));
                            },
                        });
                        return;
                    }
                    const nextLog = imageLogFromTask(log, task);
                    const applyResult = async () => {
                        await saveLog(nextLog, logActive);
                        if (!logActive()) return;
                        if (nextLog.status === "生成中") {
                            setResults((value) => updateResultByLogId(value, log.id, { task, progress: task.progress, durationMs: nextLog.durationMs, lastPolledAt: nextLog.lastPolledAt }));
                        } else {
                            setResults((value) => value.filter((item) => !imageResultMatchesLog(item, nextLog)));
                        }
                    };
                    if (generationTaskCompletedStatus(task.status) || generationTaskFailedStatus(task.status)) {
                        await runtime.complete({
                            key: runtimeEntry.key,
                            version: runtimeEntry.entry.version,
                            taskId: task.id,
                            result: task,
                            status: (result) => result.status,
                            apply: applyResult,
                        });
                    } else {
                        await applyResult();
                    }
                }),
            );
        } finally {
            claimed.forEach((item) => runtime.releasePoll(runtimeKeyOf(item.log), item.controller));
        }
    };

    const imageHideKeys = (items: GenerationLog[]) =>
        items.flatMap((item) => [item.id, canvasImageTaskDeleteId(item.task), item.task?.id, ...imageLogIdentityKeys(item)]);

    const deleteBackendImageTasks = async (items: GenerationLog[]) => {
        if (!token) return;
        const tasks = Array.from(
            new Map(
                items.flatMap((item) => {
                    const taskId = canvasImageTaskDeleteId(item.task);
                    return item.task && taskId && !taskId.startsWith("client_image_task_") ? [[taskId, { ...item.task, id: taskId }] as const] : [];
                }),
            ).values(),
        );
        await Promise.all(tasks.map((task) => deleteCanvasImageTask(imageTaskConfig(), task)));
    };

    const deleteAccountImageLogs = async (items: GenerationLog[]) => {
        if (!token) return;
        const ids = Array.from(new Set(items.flatMap((item) => [item.id, item.task?.id].filter((id): id is string => Boolean(id)))));
        if (!ids.length) return;
        await deleteImageGenerationLogs(ids);
    };

    const applyLocalImageHistoryRemoval = async (deletedLogs: GenerationLog[]) => {
        const nextLogs = logs.filter((log) => !deletedLogs.some((item) => item.id === log.id));
        const imageKeys = disposableLogStorageKeys(deletedLogs, nextLogs);
        const previewKeys = deletedLogs.flatMap((log) => log.images.map((image) => `image-result:${image.id}`));
        await writeGenerationHistoryTombstones(imageHideKeys(deletedLogs));
        await Promise.all([deleteStoredImages(imageKeys), deleteImagePreviews(previewKeys), ...deletedLogs.map((log) => logStore.removeItem(log.id))]);
        setLogs(nextLogs);
        setReferences((value) => value.filter((item) => !item.storageKey || !imageKeys.includes(item.storageKey)));
        await persistImageHistory(nextLogs, categories);
        setSelectedLogIds((value) => value.filter((id) => !deletedLogs.some((log) => log.id === id)));
        if (previewLog && deletedLogs.some((log) => log.id === previewLog.id)) {
            setPreviewLog(null);
            setResults((value) => value.filter((item) => item.status === "pending"));
        }
        await refreshLogs();
    };

    const hideAndDeleteImageLogs = async (deletedLogs: GenerationLog[]) => {
        const errors: string[] = [];
        try {
            await deleteBackendImageTasks(deletedLogs);
        } catch (error) {
            errors.push(error instanceof Error ? error.message : "从历史移除任务失败");
        }
        try {
            await deleteAccountImageLogs(deletedLogs);
        } catch (error) {
            errors.push(error instanceof Error ? error.message : "删除生成历史失败");
        }
        await applyLocalImageHistoryRemoval(deletedLogs);
        if (errors.length) throw new Error(errors.join("；"));
    };

    const deleteSelectedLogs = async () => {
        const deletedLogs = logs.filter((log) => selectedLogIds.includes(log.id));
        if (!deletedLogs.length) return;
        const hasBackendTasks = deletedLogs.some((log) => {
            const taskId = canvasImageTaskDeleteId(log.task);
            return Boolean(taskId && !taskId.startsWith("client_image_task_"));
        });
        const confirmed = await confirmHideTasksAndDeleteHistory(modal, { hasBackendTasks, historyCount: deletedLogs.length });
        if (!confirmed) return;
        try {
            await hideAndDeleteImageLogs(deletedLogs);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除生成历史失败");
        }
    };

    const deleteLog = (log: GenerationLog) => {
        const taskId = canvasImageTaskDeleteId(log.task);
        void confirmHideTasksAndDeleteHistory(modal, {
            hasBackendTasks: Boolean(taskId && !taskId.startsWith("client_image_task_")),
            historyCount: 1,
        }).then(async (confirmed) => {
            if (!confirmed) return;
            try {
                await hideAndDeleteImageLogs([log]);
            } catch (error) {
                message.error(error instanceof Error ? error.message : "删除生成历史失败");
            }
        });
    };

    const restorePendingLogResults = (sourceLogs: GenerationLog[]) => {
        const pendingLogs = sourceLogs.filter((log) => workbenchLogPollableStatus(log.status) && log.task && !log.images.length && !isGenerationHistoryTombstoned(imageLogIdentityKeys(log)));
        if (!pendingLogs.length) return;
        setResults((value) => mergePendingLogResults(value, pendingLogs));
    };

    const pollPendingLogsOnce = (sourceLogs: GenerationLog[], context: WorkflowPollContext) => {
        const pendingLogs = sourceLogs.filter((log) => workbenchLogPollableStatus(log.status) && log.task && !log.images.length && !isGenerationHistoryTombstoned(imageLogIdentityKeys(log)) && !generationRuntime.isPolling(`workbench:image:${context.token}:${log.id}`));
        if (!pendingLogs.length) return;
        void pollImageTaskLogsOnce(pendingLogs, context).catch((error) => message.error(error instanceof Error ? error.message : "轮询图片任务失败"));
    };

    useEffect(() => {
        logsRef.current = logs;
    }, [logs]);

    useEffect(() => {
        const controller = new AbortController();
        pollContextRef.current = { token: token || "", signal: controller.signal };
        return () => controller.abort();
    }, [token, userId]);

    useEffect(() => {
        restorePendingLogResults(logs);
    }, [logs]);

    useEffect(() => {
        if (!isUserReady) return;
        void ensureGenerationHistoryTombstonesLoaded().then(() => {
            if (token) {
                void loadAccountImageHistory().then((items) => syncBackendImageTasks(items)).catch(() => undefined);
                return;
            }
            void refreshLogs().then((items) => syncBackendImageTasks(items)).catch(() => undefined);
        });
    }, [isUserReady, token]);

    const pendingLogCount = logs.filter((log) => workbenchLogPollableStatus(log.status) && log.task && !log.images.length && !isGenerationHistoryTombstoned(imageLogIdentityKeys(log))).length;

    useEffect(() => {
        if (!pendingCount && !pendingLogCount) return;
        const timer = window.setInterval(() => setNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [pendingCount, pendingLogCount]);

    useEffect(() => {
        const context = pollContextRef.current;
        if (!pendingLogCount || !context) return;
        pollPendingLogsOnce(logsRef.current, context);
        const timer = window.setInterval(() => pollPendingLogsOnce(logsRef.current, context), IMAGE_TASK_POLL_INTERVAL_MS);
        return () => window.clearInterval(timer);
    }, [pendingLogCount, token, userId]);

    return {
        now,
        setNow,
        saveLog,
        refreshLogs,
        loadAccountImageHistory,
        persistImageHistory,
        syncBackendImageTasks,
        pollImageTaskLogsOnce,
        pollPendingLogsOnce,
        deleteSelectedLogs,
        deleteLog,
        pendingLogCount,
        generationRuntime,
        logsRef,
    };
}
