import type { AiConfig } from "@/lib/model-config-pure";
import { fetchVideoGenerationLogs, saveVideoGenerationLogs } from "@/services/api/generation-logs";
import { listVideoGenerationTasks } from "@/services/api/video";
import {
    isRecoverableBackendVideoTask,
    logStore,
    mergeBackendVideoTasks,
    mergeVideoLogs,
    persistStoredVideoLogs,
    readStoredLogs,
    replaceStoredVideoHistory,
    serializeLog,
    shouldSyncVideoLog,
    videoLogIdentityKeys,
    videoTaskIdentityKeys,
} from "./video-history";
import type { GenerationLog } from "./video-workbench-types";

/** 请求后端可恢复的视频生成任务，返回合并后的日志与任务日志。 */
export async function syncBackendVideoTasks(options: { token: string; config: AiConfig; baseLogs?: GenerationLog[]; fallbackLogs: GenerationLog[] }): Promise<{ mergedLogs: GenerationLog[]; recoveredLogs: GenerationLog[] } | undefined> {
    const { token, config, baseLogs } = options;
    try {
        const tasks = await listVideoGenerationTasks(config);
        const recoverableTasks = tasks.filter(isRecoverableBackendVideoTask);
        if (!recoverableTasks.length) return undefined;
        const currentLogs = baseLogs || (await readStoredLogs());
        const mergedLogs = mergeBackendVideoTasks(currentLogs, recoverableTasks, config);
        const taskKeys = new Set(recoverableTasks.flatMap(videoTaskIdentityKeys));
        const recoveredLogs = mergedLogs.filter((log) => videoLogIdentityKeys(log).some((key) => taskKeys.has(key)));
        await persistStoredVideoLogs(recoveredLogs);
        return { mergedLogs, recoveredLogs };
    } catch {
        return undefined;
    }
}

/** 拉取账号远端视频历史并与本地合并后写回。 */
export async function loadAccountVideoHistory(token: string): Promise<{ logs: GenerationLog[] } | undefined> {
    try {
        const localLogs = await readStoredLogs();
        const remoteLogs = await fetchVideoGenerationLogs<GenerationLog>(token);
        const mergedLogs = await mergeVideoLogs(remoteLogs, localLogs);
        await replaceStoredVideoHistory(mergedLogs);
        return { logs: mergedLogs };
    } catch {
        // Keep local video history available when account sync fails.
        return undefined;
    }
}

/** 持久化单条视频生成日志到账号远端。 */
export async function persistVideoLog(token: string, log: GenerationLog) {
    if (!token || !shouldSyncVideoLog(log)) return;
    await saveVideoGenerationLogs(token, [serializeLog(log)]).catch(() => undefined);
}

/** 写入本地视频日志缓存。 */
export async function storeVideoLog(log: GenerationLog) {
    await logStore.setItem(log.id, serializeLog(log));
}
