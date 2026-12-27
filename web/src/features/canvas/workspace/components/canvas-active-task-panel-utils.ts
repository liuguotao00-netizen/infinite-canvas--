import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import type { CanvasNodeData } from "@/shared/types/canvas";

const ACTIVE_NODE_STATUSES = new Set(["loading", "stopping"]);

const GENERATION_TASK_TYPE_LABELS: Record<string, string> = {
    canvas_image: "图片生成",
    canvas_video: "视频生成",
    canvas_audio: "音频生成",
    canvas_text: "文本生成",
    video: "视频生成",
};

const GENERATION_TASK_STATUS_LABELS: Record<string, string> = {
    queued: "排队中",
    running: "生成中",
    stopping: "停止中",
};

export function generationTaskTypeLabel(type?: string) {
    if (!type) return "生成任务";
    return GENERATION_TASK_TYPE_LABELS[type] ?? type.replace(/^canvas_/, "");
}

export function generationTaskStatusLabel(status?: string) {
    if (!status) return "";
    return GENERATION_TASK_STATUS_LABELS[status] ?? status;
}

/** 将进行中任务关联到画布节点：优先 clientContext.nodeId，其次 metadata.taskId / clientTaskId。 */
export function resolveGenerationTaskNodeId(task: GenerationTask, nodes: readonly CanvasNodeData[]): string | undefined {
    const ctxId = task.clientContext?.nodeId?.trim();
    if (ctxId && nodes.some((node) => node.id === ctxId)) return ctxId;
    const byTaskId = nodes.find((node) => node.metadata?.taskId === task.id);
    if (byTaskId) return byTaskId.id;
    const byLoadingTaskId = nodes.find(
        (node) => ACTIVE_NODE_STATUSES.has(node.metadata?.status || "") && node.metadata?.taskId === task.id,
    );
    if (byLoadingTaskId) return byLoadingTaskId.id;
    const parsedNodeId = parseTaskInputNodeId(task.inputJson);
    if (parsedNodeId && nodes.some((node) => node.id === parsedNodeId)) return parsedNodeId;
    return ctxId || undefined;
}

function parseTaskInputNodeId(inputJson?: string) {
    if (!inputJson?.trim()) return undefined;
    try {
        const input = JSON.parse(inputJson) as { nodeId?: string };
        const nodeId = typeof input.nodeId === "string" ? input.nodeId.trim() : "";
        return nodeId || undefined;
    } catch {
        return undefined;
    }
}

export function generationTaskNodeTitle(task: GenerationTask, nodes: readonly CanvasNodeData[], nodeId?: string) {
    const node = nodeId ? nodes.find((item) => item.id === nodeId) : undefined;
    const title = node?.title?.trim();
    if (title) return title;
    const prompt = task.prompt?.trim();
    if (prompt) return prompt.length > 48 ? `${prompt.slice(0, 48)}…` : prompt;
    return generationTaskTypeLabel(task.type);
}