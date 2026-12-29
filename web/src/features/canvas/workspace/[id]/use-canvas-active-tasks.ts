import { useQuery } from "@tanstack/react-query";

import { listGenerationTasks } from "@/shared/api/generation-task/generation-task";
import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import { TASKS_ACTIVE_POLL_MS, TASKS_IDLE_POLL_MS } from "../agent/core/canvas-agent-polling";

export const canvasActiveTasksQueryKey = (projectId: string) => ["canvas-active-tasks", projectId] as const;

/** 画布活动任务：有任务保持 10s，空闲退避到 30s；页面隐藏暂停，聚焦与任务提交后由 invalidate 立即刷新。 */
export function useCanvasActiveTasks(projectId: string, enabled: boolean) {
    return useQuery<GenerationTask[]>({
        queryKey: canvasActiveTasksQueryKey(projectId),
        queryFn: ({ signal }) =>
            listGenerationTasks(
                {
                    limit: 30,
                    types: ["canvas_image", "canvas_video", "canvas_audio", "canvas_text", "video"],
                    projectId,
                    activeOnly: true,
                },
                signal,
            ),
        enabled: enabled && Boolean(projectId),
        refetchInterval: (query) => ((query.state.data?.length ?? 0) > 0 ? TASKS_ACTIVE_POLL_MS : TASKS_IDLE_POLL_MS),
        refetchIntervalInBackground: false,
        refetchOnWindowFocus: true,
    });
}
