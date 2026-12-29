
import { sanitizeAssetGenerationInfo, type AssetGenerationInfo } from "@/shared/lib/asset-generation";
import { consumeGenerationTaskNode } from "@/shared/runtime-bridge";
import type { MaterializeOutput, MaterializeTask } from "../services/generation/generation-task-materializer";
import type { Dispatch, SetStateAction } from "react";

import { type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import {
    applyCanvasGenerationTaskNodeEffect,
    canvasGenerationEffectKey,
    isCanvasGenerationDurableAckError,
} from "@/shared/runtime-bridge";
import { generationEffectApplied } from "@/features/canvas/services/generation-consumer-dedupe";
import { commitRunningTaskProgress, commitTerminalTaskWithoutMedia } from "./canvas-generation-terminal";
import { setCanvasNodeTaskProgressWithMirror } from "./[id]/hooks/use-canvas-generation-store";
import type { GenerationRuntimeRegistry } from "@/shared/generation-runtime";
import { generationTaskTerminalStatus } from "@/shared/lib/generation-task-status";

import { canvasTaskHasMedia, canvasTaskMedia, type CanvasSummaryCarrier } from "./canvas-generation-task-types";
import { stampNodeInputSnapshot } from "../generation/domain/node-dependencies";
import { createDeliveryReceipt } from "@/shared/lib/delivery-receipt";
import { deliveryAlreadyDelivered, stampDeliveryReceipt } from "../generation/domain/delivery-receipt";

export { buildGenerationConfig } from "../generation/domain/config";
export { getGenerationCount, parseCanvasTaskTime, canvasUsesWorkflowProvider, canvasVideoTaskId, canvasVideoTaskFromMetadata, canvasTaskHasMedia, canvasTaskMediaURL, canvasStoredTaskCompleted, canvasNodeHasDurableGenerationResult } from "./canvas-generation-task-types";
export type { CanvasTaskMediaSize, CanvasNodeTaskRun } from "./canvas-generation-task-types";
export {
    applyCanvasAudioTaskUpdate,
    applyCanvasVideoTaskUpdate,
    restoreVideoDraftAfterUpgradeFailure,
    type VideoDraftPreviousMediaSnapshot,
} from "./canvas-generation-task-media";
export { applyCanvasImageTaskUpdate, applyCanvasImageTaskConnections } from "./canvas-generation-task-image";
export { submitCanvasWorkflowTask, workflowImageTask, workflowVideoTask, workflowAudioTask } from "./canvas-generation-workflow";



function materializeTaskFromCanvas(task: CanvasSummaryCarrier & { id: string }, kind: "image" | "video" | "audio", generation?: AssetGenerationInfo): MaterializeTask {
    const media = canvasTaskMedia(task, kind);
    const outputs: MaterializeOutput[] = media.media.map((item, index) => {
        const stamped = task.outputs?.find((output) => output.outputIndex === index);
        return {
            outputIndex: index,
            mediaType: item.mediaType || kind,
            providerArtifactRef: item.storageKey || stamped?.providerArtifactRef,
            storageKey: item.storageKey,
            materializedAssetId: stamped?.materializedAssetId,
            mimeType: item.mimeType,
            bytes: item.bytes,
            width: item.width,
            height: item.height,
            url: media.urls[index],
        };
    });
    const mergedGeneration = sanitizeAssetGenerationInfo(generation) ?? sanitizeAssetGenerationInfo(task.generation);
    return { id: task.id, status: "succeeded", prompt: task.prompt, resultJson: task.resultJson, outputs, ...(mergedGeneration ? { generation: mergedGeneration } : {}) };
}

export function shouldReportGenerationTaskPersistError(error: unknown) {
    return !isCanvasGenerationDurableAckError(error);
}

/**
 * 画布结果落盘端口：只负责节点更新与 durable ACK 副作用，不维护任务状态机/版本/取消。
 * 状态迁移与幂等 ACK 由 shared/generation-runtime 的 complete/ack 统一驱动。
 */
export async function applyGenerationTaskResultPort<T extends CanvasSummaryCarrier & { id: string; status?: string }>(input: {
    nodeId: string;
    canvasId: string;
    task: T;
    kind: "image" | "video" | "audio";
    generation?: AssetGenerationInfo;
    signal?: AbortSignal;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    connectionsRef: { current: CanvasConnection[] };
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    commitNodes: (nodes: CanvasNodeData[], task: T) => CanvasNodeData[];
    commitConnections?: (connections: CanvasConnection[], task: T) => CanvasConnection[];
}): Promise<"applied" | "aborted"> {
    if (!input.task.id) return "applied";
    if (!canvasTaskHasMedia(input.task, input.kind)) {
        if (!generationTaskTerminalStatus(input.task.status)) return commitRunningTaskProgress(input);
        return commitTerminalTaskWithoutMedia(input);
    }
    await consumeGenerationTaskNode(materializeTaskFromCanvas(input.task, input.kind, input.generation), input.nodeId, 0, async ({ task: done, output, signal }) => {
        const outputs = (done.outputs?.length ? done.outputs : [output]).map((item) => ({ ...item }));
        const imageStorage = input.kind === "image"
            ? outputs.map((item, index) => {
                const previous = input.task.imageStorage?.[index];
                return {
                    url: item.url || previous?.url || "",
                    storageKey: item.storageKey || previous?.storageKey || "",
                    width: item.width || previous?.width || (index === 0 ? input.task.width : 0) || 0,
                    height: item.height || previous?.height || (index === 0 ? input.task.height : 0) || 0,
                    bytes: item.bytes || previous?.bytes || 0,
                    mimeType: item.mimeType || previous?.mimeType || "image/png",
                };
            })
            : input.task.imageStorage;
        const effectKey = canvasGenerationEffectKey(done.id, input.nodeId);
        const receipt = createDeliveryReceipt({
            sourceKind: "task",
            taskId: done.id,
            outputIndex: output.outputIndex ?? 0,
            targetNodeId: input.nodeId,
            intent: "replace",
            resourceKey: output.storageKey || outputs[0]?.storageKey || input.task.storageKey || output.url || "",
        });
        const existing = input.nodesRef.current.find((node) => node.id === input.nodeId);
        if (existing && generationEffectApplied(existing.metadata || {}, effectKey) && (existing.metadata?.content || existing.metadata?.storageKey)) return;
        // 回执丢失但目标节点已持有同一产物时先核对目标，禁止重复写回或追加版本。
        if (existing && deliveryAlreadyDelivered([existing], receipt) && (existing.metadata?.content || existing.metadata?.storageKey)) return;
        const readyTask = {
            ...input.task,
            outputs,
            storageKey: output.storageKey || input.task.storageKey,
            ...(input.kind === "image" ? { imageStorage } : {}),
        };
        const previousNodes = input.nodesRef.current;
        const previousConnections = input.connectionsRef.current;
        const appliedNodes = stampDeliveryReceipt(stampNodeInputSnapshot(input.commitNodes(previousNodes, readyTask), previousNodes, previousConnections, input.nodeId), receipt);
        const connections = input.commitConnections?.(previousConnections, readyTask);
        await applyCanvasGenerationTaskNodeEffect({
            projectId: input.canvasId,
            nodeId: input.nodeId,
            task: done,
            output,
            effectKey,
            signal,
            nodesRef: input.nodesRef,
            setNodes: input.setNodes,
            previousNodes,
            appliedNodes,
            previousConnections: connections ? previousConnections : undefined,
            connections,
            setConnections: input.setConnections,
        });
        const mirrorRootId = existing?.metadata?.batchRootId && previousNodes.some((item) => item.id === existing.metadata?.batchRootId && item.metadata?.isBatchRoot && item.metadata.primaryImageId === input.nodeId)
            ? existing.metadata.batchRootId
            : undefined;
        setCanvasNodeTaskProgressWithMirror(input.canvasId, input.nodeId, null, mirrorRootId);
    }, { signal: input.signal });
    return "applied";
}

/**
 * 画布任务结果落盘适配器：
 * - 任务版本校验、终态结算与成功 ACK 全部委托给共享 generationRuntime（画布只提供落盘端口）；
 * - 所有调用都必须提供运行时，不再保留绕过状态机的旧落盘分支。
 */
export async function applyGenerationTaskResultToNodes<T extends CanvasSummaryCarrier & { id: string; status?: string }>(input: {
    nodeId: string;
    canvasId: string;
    task: T;
    kind: "image" | "video" | "audio";
    generation?: AssetGenerationInfo;
    signal?: AbortSignal;
    runtime: GenerationRuntimeRegistry;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    connectionsRef: { current: CanvasConnection[] };
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    commitNodes: (nodes: CanvasNodeData[], task: T) => CanvasNodeData[];
    commitConnections?: (connections: CanvasConnection[], task: T) => CanvasConnection[];
    onError?: (error: unknown) => void;
}): Promise<"applied" | "failed" | "aborted"> {
    if (!input.task.id) return "applied";
    const runtime = input.runtime;
    const runtimeKey = `${input.canvasId}:${input.nodeId}`;
    const handleFailure = (error: unknown) => {
        if (input.signal?.aborted || (error instanceof DOMException && error.name === "AbortError")) return "aborted" as const;
        if (input.onError) {
            input.onError(error);
            return "failed" as const;
        }
        throw error;
    };
    // 已停止的任务不再被迟到结果复活；其余交给运行时版本/ACK 统一编排。
    if (runtime.get(runtimeKey)?.status === "stopped") return "aborted";
    const entry = runtime.track(runtimeKey, input.task.id);
    try {
        const outcome = await runtime.complete<T>({
            key: runtimeKey,
            version: entry.version,
            taskId: input.task.id,
            result: input.task,
            status: (task) => task.status,
            effectKey: canvasGenerationEffectKey(input.task.id, input.nodeId),
            signal: input.signal,
            apply: async (task, _current, signal) => {
                const result = await applyGenerationTaskResultPort({ ...input, task, signal: signal ?? input.signal });
                if (result === "aborted") throw new DOMException("The operation was aborted", "AbortError");
            },
        });
        if (outcome.status === "discarded") return "aborted";
        return "applied";
    } catch (error) {
        if (runtime.isCurrent(runtimeKey, entry.version) && !input.signal?.aborted) {
            runtime.settle(runtimeKey, entry.version, { status: "failed", taskId: input.task.id, error: error instanceof Error ? error.message : "生成结果保存失败" });
        }
        return handleFailure(error);
    }
}
