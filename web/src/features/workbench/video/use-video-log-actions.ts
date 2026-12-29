










import { workbenchLogPollableStatus, workbenchLogStoppedStatus } from "@/shared/lib/generation-task-status";
import { deleteStoredMedia } from "@/shared/media/file-storage";
import { deleteStoredImages } from "@/shared/media/image-storage";
import { deleteVideoGenerationLogs } from "@/shared/api/generation-logs";
import { deleteVideoGenerationTask } from "@/shared/api/video";
import { confirmHideTasksAndDeleteHistory } from "@/shared/lib/generation-history-hide";
import { isGenerationHistoryTombstoned, writeGenerationHistoryTombstones } from "@/shared/lib/generation-history-tombstones";









import type { ReferenceImage } from "@/shared/types/image";

import type { GenerationLog } from "@/features/workbench/services/generation-history/video-workbench-types";
import { dedupeVideoLogs, defaultKlingElementList, disposableLogStorageKeys, isLocalClientVideoTask, logStore, mergePendingLogResults, readStoredLogs, sortVideoLogs, videoLogDeleteKeys, videoLogRejectsDurableSuccess, videoResultIdentityKeys } from "@/features/workbench/services/generation-history/video-history";
import { loadAccountVideoHistory as loadAccountVideoHistoryFromServer, persistVideoLog as persistVideoLogToServer, storeVideoLog, syncBackendVideoTasks as syncBackendVideoTasksFromServer } from "@/features/workbench/services/generation-history/video-history-sync";





import type { VideoPageState } from "./use-video-page-state";

/**
 * useVideoLogActions：视频工作台拆分出的动作 Hook，依赖参数注入的状态与其他动作，避免页面单文件承载全部闭包。
 */
export function useVideoLogActions(state: VideoPageState) {
    const { message, modal, updateConfig, token, setPrompt, setNegativePrompt, results, setResults, logs, setLogs, selectedLogIds, setSelectedLogIds, previewLog, setPreviewLog, videoTaskRunsRef, logsRef, effectiveConfigRef, usesBackendVideoTasks, references, setReferences, firstFrame, setFirstFrame, lastFrame, setLastFrame, videoReferences, setVideoReferences, audioReferences, setAudioReferences } = state;
    const createSession = () => {
        setPrompt("");
        setNegativePrompt("");
        setReferences([]);
        setFirstFrame(null);
        setLastFrame(null);
        setVideoReferences([]);
        setAudioReferences([]);
        updateConfig("videoElementList", defaultKlingElementList());
        setResults((value) => value.filter((item) => item.status === "pending" || item.status === "stopping"));
        setSelectedLogIds([]);
        setPreviewLog(null);
    };

    const deleteSelectedLogs = async (ids = selectedLogIds) => {
        const selectedLogs = logs.filter((log) => ids.includes(log.id));
        const deleteKeys = new Set(selectedLogs.flatMap(videoLogDeleteKeys));
        const deletedLogs = logs.filter((log) => ids.includes(log.id) || videoLogDeleteKeys(log).some((key) => deleteKeys.has(key)));
        if (!deletedLogs.length) return;
        const hasBackendTasks = deletedLogs.some((log) => log.task && (log.taskBackend === "account" || !isLocalClientVideoTask(log.task)));
        const confirmed = await confirmHideTasksAndDeleteHistory(modal, { hasBackendTasks, historyCount: deletedLogs.length });
        if (!confirmed) return;
        const nextLogs = logs.filter((log) => !deletedLogs.some((deleted) => deleted.id === log.id));
        const keys = disposableLogStorageKeys(
            deletedLogs,
            nextLogs,
            [firstFrame, lastFrame, ...references].filter((item): item is ReferenceImage => Boolean(item)),
            [...videoReferences, ...audioReferences],
            results,
        );
        const errors: string[] = [];
        try {
            await deleteBackendVideoTasks(deletedLogs);
        } catch (error) {
            errors.push(error instanceof Error ? error.message : "从历史移除任务失败");
        }
        try {
            await deleteAccountVideoLogs(deletedLogs);
        } catch (error) {
            errors.push(error instanceof Error ? error.message : "删除生成历史失败");
        }
        await writeGenerationHistoryTombstones(deletedLogs.flatMap(videoLogDeleteKeys));
        try {
            await Promise.all([deleteStoredMedia(keys.media), deleteStoredImages(keys.images), ...deletedLogs.map((log) => logStore.removeItem(log.id))]);
        } catch (error) {
            errors.push(error instanceof Error ? error.message : "本地历史删除失败");
        }
        setLogs(nextLogs);
        logsRef.current = nextLogs;
        deletedLogs.forEach((log) => videoTaskRunsRef.current.delete(log.id));
        const deletedIds = new Set([...ids, ...deletedLogs.map((log) => log.id)]);
        const deletingPreview = Boolean(previewLog && deletedLogs.some((log) => log.id === previewLog.id));
        setResults((value) => {
            const remaining = value.filter(
                (item) =>
                    !deletedIds.has(item.id) &&
                    !deletedIds.has(item.taskLogId || "") &&
                    !videoResultIdentityKeys(item).some((key) => deleteKeys.has(key)),
            );
            // 删除当前预览日志时保留其他仍在途的 pending / stopping 任务卡片，避免误清其他生成中任务。
            return deletingPreview
                ? remaining.filter((item) => item.status === "pending" || item.status === "stopping")
                : remaining;
        });
        if (deletingPreview) setPreviewLog(null);
        setSelectedLogIds((value) => value.filter((id) => !deletedIds.has(id)));
        if (errors.length) message.error(errors.join("；"));
    };

    const deleteBackendVideoTasks = async (items: GenerationLog[]) => {
        const config = effectiveConfigRef.current;
        if (!token || !usesBackendVideoTasks(config)) return;
        await Promise.all(items.filter((item) => item.task && (item.taskBackend === "account" || !isLocalClientVideoTask(item.task))).map((item) => deleteVideoGenerationTask(config, item.task)));
    };

    const deleteAccountVideoLogs = async (items: GenerationLog[]) => {
        if (!token) return;
        const ids = Array.from(new Set(items.flatMap(videoLogDeleteKeys)));
        if (!ids.length) return;
        await deleteVideoGenerationLogs(ids);
    };

    const refreshLogs = async () => {
        const nextLogs = await readStoredLogs();
        setLogs(nextLogs);
        return nextLogs;
    };

    const syncBackendVideoTasks = async (baseLogs?: GenerationLog[]) => {
        const config = effectiveConfigRef.current;
        if (!token || !usesBackendVideoTasks(config)) return baseLogs || logsRef.current;
        const result = await syncBackendVideoTasksFromServer({ config, baseLogs, fallbackLogs: logsRef.current });
        if (!result) return baseLogs || logsRef.current;
        setLogs((value) => dedupeVideoLogs([...result.mergedLogs, ...value.filter((log) => workbenchLogStoppedStatus(log.status))]));
        setResults((value) =>
            mergePendingLogResults(
                value,
                result.mergedLogs.filter((log) => workbenchLogPollableStatus(log.status) && log.task && !log.video && !isGenerationHistoryTombstoned(videoLogDeleteKeys(log))),
            ),
        );
        return result.mergedLogs;
    };

    const loadAccountVideoHistory = async () => {
        const result = await loadAccountVideoHistoryFromServer();
        if (!result) return undefined;
        const mergedLogs = result.logs;
        setLogs((value) => dedupeVideoLogs([...mergedLogs, ...value.filter((log) => workbenchLogStoppedStatus(log.status))]));
        return mergedLogs;
    };

    const persistVideoLog = async (log: GenerationLog) => {
        await persistVideoLogToServer(log);
    };

    const saveGenerationLog = async (log: GenerationLog, active: () => boolean = () => true) => {
        if (!active()) return;
        if (videoLogRejectsDurableSuccess(log)) throw new Error("生成视频没有可保存的引用");
        await storeVideoLog(log);
        if (!active()) return;
        logsRef.current = sortVideoLogs([log, ...logsRef.current.filter((item) => item.id !== log.id)]);
        setLogs((value) => (active() ? sortVideoLogs([log, ...value.filter((item) => item.id !== log.id)]) : value));
    };

    const finalizeGenerationLog = async (log: GenerationLog, active: () => boolean = () => true) => {
        await saveGenerationLog(log, active);
        if (!active()) return;
        const run = videoTaskRunsRef.current.get(log.id);
        if (run?.stopping) run.settledLog = log;
        const nextLogs = await readStoredLogs();
        if (!active()) return;
        setLogs((value) => (active() ? dedupeVideoLogs([...nextLogs, ...value.filter((item) => workbenchLogStoppedStatus(item.status))]) : value));
        await persistVideoLog(log);
    };


    return {
        createSession,
        deleteSelectedLogs,
        deleteBackendVideoTasks,
        deleteAccountVideoLogs,
        refreshLogs,
        syncBackendVideoTasks,
        loadAccountVideoHistory,
        persistVideoLog,
        saveGenerationLog,
        finalizeGenerationLog,
    };
}

export type VideoLogActions = ReturnType<typeof useVideoLogActions>;
