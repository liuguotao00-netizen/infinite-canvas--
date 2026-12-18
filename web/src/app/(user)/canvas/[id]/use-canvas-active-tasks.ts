import { useQuery } from "@tanstack/react-query";

import { listGenerationTasks, type GenerationTask } from "@/services/api/task-center";

const ACTIVE = new Set(["queued", "running", "pending", "processing"]);

export function useCanvasActiveTasks(projectId: string, enabled: boolean) {
    return useQuery<GenerationTask[]>({
        queryKey: ["canvas-active-tasks", projectId],
        queryFn: async ({ signal }) => {
            const tasks = await listGenerationTasks(30, { projectId, activeOnly: true }, undefined, signal);
            return tasks.filter((task) => (!task.projectId || task.projectId === projectId) && ACTIVE.has(task.status)).slice(0, 8);
        },
        enabled: enabled && Boolean(projectId),
        refetchInterval: 10_000,
        refetchIntervalInBackground: false,
        refetchOnWindowFocus: true,
    });
}
