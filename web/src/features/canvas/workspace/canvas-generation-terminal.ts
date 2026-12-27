import type { Dispatch, SetStateAction } from "react";

import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import type { CanvasNodeData } from "@/shared/types/canvas";

/** 无媒体的进行中任务只在进度变化时提交节点，避免轮询持续刷新导致无意义重渲染与自动保存。 */
export function commitRunningTaskProgress<T extends { id: string; status?: string; progress?: number }>(input: {
    nodeId: string;
    task: T;
    signal?: AbortSignal;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    commitNodes: (nodes: CanvasNodeData[], task: T) => CanvasNodeData[];
}): "applied" | "aborted" {
    if (input.signal?.aborted) return "aborted";
    const node = input.nodesRef.current.find((item) => item.id === input.nodeId);
    if (!node || node.metadata?.status === "stopped" || node.metadata?.status === "stopping") return "applied";
    const progress = typeof input.task.progress === "number" ? Math.max(0, Math.min(100, input.task.progress)) : undefined;
    if (progress === undefined || node.metadata?.progress === progress) return "applied";
    const previousNodes = input.nodesRef.current;
    const appliedNodes = input.commitNodes(previousNodes, input.task);
    if (appliedNodes === previousNodes) return "applied";
    input.nodesRef.current = appliedNodes;
    input.setNodes((current) => input.commitNodes(current, input.task));
    return "applied";
}

/** 无媒体的终态任务（失败/完成但没有输出）也必须提交节点状态，否则节点会停在 loading 被持续轮询。 */
export function commitTerminalTaskWithoutMedia<T extends { id: string; status?: string }>(input: {
    task: T;
    signal?: AbortSignal;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    commitNodes: (nodes: CanvasNodeData[], task: T) => CanvasNodeData[];
}): "applied" | "aborted" {
    const status = input.task.status;
    if (!generationTaskCompletedStatus(status) && !generationTaskFailedStatus(status) && !generationTaskStoppedStatus(status)) return "applied";
    if (input.signal?.aborted) return "aborted";
    const previousNodes = input.nodesRef.current;
    const appliedNodes = input.commitNodes(previousNodes, input.task);
    if (appliedNodes === previousNodes) return "applied";
    input.nodesRef.current = appliedNodes;
    input.setNodes((current) => input.commitNodes(current, input.task));
    return "applied";
}
