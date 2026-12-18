import { getGenerationTask, listGenerationTasks as listUnifiedTasks, type GenerationTask as UnifiedGenerationTask } from "@/services/api/generation-task";

export type GenerationTask = {
    id: string;
    type: string;
    status: string;
    projectId?: string;
    createdAt: string;
    updatedAt?: string;
    inputJson?: string;
    resultJson?: string;
    model?: string;
    clientContext?: { nodeId?: string };
};

function asTask(value: UnifiedGenerationTask): GenerationTask {
    return {
        id: value.id || "",
        type: value.type || "",
        status: value.status || "",
        projectId: value.projectId || value.sourceId || "",
        createdAt: value.createdAt || "",
        updatedAt: value.updatedAt,
        resultJson: value.resultJson,
        model: value.model || "",
        clientContext: { nodeId: value.clientContext?.nodeId || "" },
    };
}

export async function listGenerationTasks(limit: number, filter: { projectId?: string; activeOnly?: boolean; types?: string[] } = {}, _token?: string, _signal?: AbortSignal) {
    const rows = await listUnifiedTasks({
        limit,
        types: filter.types || ["canvas_image", "canvas_video", "canvas_audio", "canvas_text", "video"],
    });
    return (Array.isArray(rows) ? rows : [])
        .map(asTask)
        .filter((task) => !filter.projectId || !task.projectId || task.projectId === filter.projectId)
        .filter((task) => !filter.activeOnly || ["queued", "running", "pending", "processing"].includes(task.status));
}

export async function queryGenerationTask(id: string, _options?: { signal?: AbortSignal }) {
    const result = await getGenerationTask(id);
    return asTask(result.task);
}
