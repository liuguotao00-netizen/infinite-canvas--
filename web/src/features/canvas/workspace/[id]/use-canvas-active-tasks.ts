import { useQuery } from "@tanstack/react-query";

import { listGenerationTasks } from "@/shared/api/task-center";
import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";

export function useCanvasActiveTasks(projectId: string, enabled: boolean) {
    return useQuery<GenerationTask[]>({
        queryKey: ["canvas-active-tasks", projectId],
        queryFn: ({ signal }) => listGenerationTasks(30, { projectId, activeOnly: true }, signal),
        enabled: enabled && Boolean(projectId),
        refetchInterval: 10_000,
        refetchIntervalInBackground: false,
        refetchOnWindowFocus: true,
    });
}
