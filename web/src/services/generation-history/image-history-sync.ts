import type { AiConfig } from "@/lib/model-config-pure";
import { fetchImageGenerationLogs, saveImageGenerationLogs } from "@/services/api/generation-logs";
import { listCanvasImageTasks } from "@/services/api/image";
import {
    imageLogIdentityKeys,
    imageTaskIdentityKeys,
    isRecoverableImageTask,
    logStore,
    mergeBackendImageTasks,
    mergeGenerationLogs,
    readStoredCategories,
    readStoredLogs,
    replaceStoredImageHistory,
    serializeLog,
    withWorkflowLogCategories,
} from "./image-history";
import type { GenerationCategory, GenerationLog } from "./image-workbench-types";

/** 拉取账号远端生图历史并与本地历史合并、落回本地存储。 */
export async function loadAccountImageHistory(token: string): Promise<{ logs: GenerationLog[]; categories: GenerationCategory[] } | undefined> {
    try {
        const localLogs = await readStoredLogs();
        const storedCategories = await readStoredCategories();
        const remoteLogs = await fetchImageGenerationLogs<GenerationLog>(token);
        const mergedLogs = await mergeGenerationLogs(remoteLogs, localLogs);
        const categorized = withWorkflowLogCategories(mergedLogs, storedCategories);
        await replaceStoredImageHistory(categorized.logs, categorized.categories);
        return { logs: categorized.logs, categories: categorized.categories };
    } catch {
        // Keep local history available when account sync fails.
        return undefined;
    }
}

/** 把本地生图历史同步到账号远端。 */
export async function persistAccountImageHistory(token: string, logs: GenerationLog[]) {
    if (!token) return;
    await saveImageGenerationLogs(token, logs.map(serializeLog)).catch(() => undefined);
}

/** 同步未完成后端生图任务，返回合并后的日志与回收任务日志。 */
export async function syncBackendImageTasks(options: { token: string; config: AiConfig; baseLogs?: GenerationLog[]; fallbackLogs: GenerationLog[] }): Promise<{ mergedLogs: GenerationLog[]; recoveredLogs: GenerationLog[] } | undefined> {
    const { token, config, baseLogs } = options;
    try {
        const tasks = await listCanvasImageTasks(config, ["image-workbench", "workflow"]);
        const recoverableTasks = tasks.filter(isRecoverableImageTask);
        if (!recoverableTasks.length) return undefined;
        const currentLogs = baseLogs || (await readStoredLogs());
        const mergedLogs = mergeBackendImageTasks(currentLogs, recoverableTasks, config);
        const taskIds = new Set(recoverableTasks.flatMap(imageTaskIdentityKeys));
        const recoveredLogs = mergedLogs.filter((log) => imageLogIdentityKeys(log).some((key) => taskIds.has(key)));
        await Promise.all(recoveredLogs.map((log) => logStore.setItem(log.id, serializeLog(log))));
        return { mergedLogs, recoveredLogs };
    } catch {
        return undefined;
    }
}
