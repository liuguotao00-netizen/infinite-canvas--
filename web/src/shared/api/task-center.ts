import { getGenerationTask, listGenerationTasks as listUnifiedTasks } from "@/shared/api/generation-task/generation-task";

/** 任务中心摘要沿用统一任务结构，避免与生成任务 API 类型分叉。 */
export async function listGenerationTasks(
    limit: number,
    filter: { projectId?: string; activeOnly?: boolean; statuses?: string[]; types?: string[] } = {},
    signal?: AbortSignal,
) {
    // projectId/activeOnly/status 全部透传服务端过滤，前端不再做截断式过滤。
    return listUnifiedTasks(
        {
            limit,
            types: filter.types || ["canvas_image", "canvas_video", "canvas_audio", "canvas_text", "video"],
            ...(filter.projectId ? { projectId: filter.projectId } : {}),
            ...(filter.activeOnly ? { activeOnly: true } : {}),
            ...(filter.statuses?.length ? { statuses: filter.statuses } : {}),
        },
        signal,
    );
}

export async function queryGenerationTask(id: string, options?: { signal?: AbortSignal }) {
    const result = await getGenerationTask(id, options?.signal);
    return result.task;
}
