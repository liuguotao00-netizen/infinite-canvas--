import type { Dispatch, SetStateAction } from "react";

import { generationTaskCompletedStatus, generationTaskFailedStatus, generationTaskStoppedStatus } from "@/shared/lib/generation-task-status";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { setCanvasNodeTaskProgressWithMirror } from "./[id]/hooks/use-canvas-generation-store";

function findMirrorRootId(nodes: readonly CanvasNodeData[], nodeId: string): string | undefined {
    const target = nodes.find((item) => item.id === nodeId);
    const batchRootId = target?.metadata?.batchRootId;
    if (!batchRootId) return undefined;
    const root = nodes.find((item) => item.id === batchRootId && item.metadata?.isBatchRoot);
    if (!root || root.metadata?.primaryImageId !== nodeId) return undefined;
    return root.id;
}

/**
 * 无媒体的进行中任务轮询进度硬切至纯内存瞬态存储：
 * - 实时 progress 仅通过 setCanvasNodeTaskProgress 局部通知目标 LoadingContent；
 * - 绝不因纯进度变化写回 CanvasProject.nodes[]，避免触发 localVersionById/IndexedDB/云端同步风暴；
 * - 仅当状态跃迁或任务身份等持久化字段确实发生变化时才提交持久节点。
 */
export function commitRunningTaskProgress<T extends { id: string; status?: string; progress?: number }>(input: {
    canvasId?: string;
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
    if (progress !== undefined && input.canvasId) {
        setCanvasNodeTaskProgressWithMirror(input.canvasId, input.nodeId, progress, findMirrorRootId(input.nodesRef.current, input.nodeId));
    }
    const previousNodes = input.nodesRef.current;
    const appliedNodes = input.commitNodes(previousNodes, input.task);
    if (appliedNodes === previousNodes) return "applied";
    const nextNode = appliedNodes.find((item) => item.id === input.nodeId);
    // 兜底守卫：若外部 commitNodes 仅修改了瞬态 progress/durationMs 而未改变任何权威持久字段，阻止写回持久文档。
    if (nextNode && onlyTransientRunningFieldsChanged(node, nextNode)) return "applied";
    input.nodesRef.current = appliedNodes;
    input.setNodes((current) => input.commitNodes(current, input.task));
    return "applied";
}

function onlyTransientRunningFieldsChanged(previous: CanvasNodeData, next: CanvasNodeData): boolean {
    if (
        previous.type !== next.type ||
        previous.title !== next.title ||
        previous.width !== next.width ||
        previous.height !== next.height ||
        previous.position.x !== next.position.x ||
        previous.position.y !== next.position.y
    ) {
        return false;
    }
    const prevMeta = previous.metadata || {};
    const nextMeta = next.metadata || {};
    const keys = new Set([...Object.keys(prevMeta), ...Object.keys(nextMeta)]);
    for (const key of keys) {
        if (key === "progress" || key === "durationMs") continue;
        if (Reflect.get(prevMeta, key) !== Reflect.get(nextMeta, key)) return false;
    }
    return true;
}

/** 无媒体的终态任务（失败/停止/完成但没有输出）必须提交节点终态并清理纯内存瞬态进度。 */
export function commitTerminalTaskWithoutMedia<T extends { id: string; status?: string }>(input: {
    canvasId?: string;
    nodeId?: string;
    task: T;
    signal?: AbortSignal;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    commitNodes: (nodes: CanvasNodeData[], task: T) => CanvasNodeData[];
}): "applied" | "aborted" {
    const status = input.task.status;
    if (!generationTaskCompletedStatus(status) && !generationTaskFailedStatus(status) && !generationTaskStoppedStatus(status)) return "applied";
    if (input.signal?.aborted) return "aborted";
    if (input.canvasId && input.nodeId) {
        setCanvasNodeTaskProgressWithMirror(input.canvasId, input.nodeId, null, findMirrorRootId(input.nodesRef.current, input.nodeId));
    }
    const previousNodes = input.nodesRef.current;
    const appliedNodes = input.commitNodes(previousNodes, input.task);
    if (appliedNodes === previousNodes) return "applied";
    input.nodesRef.current = appliedNodes;
    input.setNodes((current) => input.commitNodes(current, input.task));
    return "applied";
}
