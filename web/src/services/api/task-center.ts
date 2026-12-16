import { getGenerationTask, listGenerationTasks as listUnifiedTasks, type GenerationTask as UnifiedGenerationTask } from "@/services/api/generation-task";

export type GenerationTask = {
    id: string;
    type: string;
    status: string;
    projectId?: string;
    createdAt: string;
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
        resultJson: value.resultJson,
        model: value.model || "",
        clientContext: { nodeId: value.clientContext?.nodeId || "" },
    };
}

export async function listGenerationTasks(limit: number, _filter: { projectId?: string } = {}, _token?: string, _signal?: AbortSignal) {
    const rows = await listUnifiedTasks({ limit, types: ["canvas_text"] });
    return (Array.isArray(rows) ? rows : []).map(asTask);
}

export async function queryGenerationTask(id: string, _options?: { signal?: AbortSignal }) {
    const result = await getGenerationTask(id);
    return asTask(result.task);
}
