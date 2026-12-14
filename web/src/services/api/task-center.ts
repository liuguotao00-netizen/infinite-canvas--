import { getGenerationTask, listGenerationTasks as listUnifiedTasks } from "@/services/api/generation-task";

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

function asTask(value: Record<string, unknown>): GenerationTask {
    const input = value.input && typeof value.input === "object" ? value.input : {};
    return {
        id: String(value.id || ""),
        type: String(value.type || ""),
        status: String(value.status || ""),
        projectId: String(value.sourceId || value.projectId || ""),
        createdAt: String(value.createdAt || value.created_at || ""),
        inputJson: typeof value.inputJson === "string" ? value.inputJson : JSON.stringify(input || {}),
        resultJson: typeof value.resultJson === "string" ? value.resultJson : JSON.stringify(value.result || value.output || {}),
        model: String(value.model || ""),
        clientContext: { nodeId: String((value.nodeId as string) || ((input as Record<string, unknown>).nodeId as string) || "") },
    };
}

export async function listGenerationTasks(limit: number, _filter: { projectId?: string } = {}, _token?: string, _signal?: AbortSignal) {
    const rows = await listUnifiedTasks({ limit, types: ["canvas_text"] });
    return (Array.isArray(rows) ? rows : []).map((row) => asTask(row as Record<string, unknown>));
}

export async function queryGenerationTask(id: string, _options?: { signal?: AbortSignal }) {
    const result = await getGenerationTask(id);
    return asTask((result.task || result) as Record<string, unknown>);
}
