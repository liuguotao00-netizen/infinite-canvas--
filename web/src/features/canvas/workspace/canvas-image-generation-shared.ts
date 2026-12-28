import type { CanvasImageTask } from "@/shared/api/image";



import { withGenerationDuration, type AssetGenerationInfo } from "@/shared/lib/asset-generation";





import { resolveImageUrl } from "@/shared/media/image-storage";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { ReferenceImage } from "@/shared/types/image";


import type { CanvasImageAngleParams } from "./components/canvas-node-angle-dialog";

import { applyCanvasImageTaskConnections, applyCanvasImageTaskUpdate, applyGenerationTaskResultToNodes } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost } from "./canvas-generation-executor-types";

import { CanvasNodeType, type CanvasConnection, type CanvasImageGenerationType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";






/** 图片/全景图生成执行器共享的状态常量、元数据构造与结果提交辅助。 */
export const NODE_STATUS_LOADING = "loading" as const;
export const NODE_STATUS_SUCCESS = "success" as const;
export const NODE_STATUS_ERROR = "error" as const;

function referenceUrl(image: ReferenceImage) {
    return image.storageKey || image.url || (!image.dataUrl.startsWith("data:") ? image.dataUrl : undefined);
}

export function buildImageGenerationMetadata(type: CanvasImageGenerationType, config: AiConfig, count: number, references: ReferenceImage[]): CanvasNodeMetadata {
    return {
        generationType: type,
        model: config.model,
        channelId: config.imageChannelId || config.activeChannelId,
        size: config.size,
        quality: config.quality,
        imageOutputFormat: config.imageOutputFormat || "",
        count,
        references: references.map(referenceUrl).filter((url): url is string => Boolean(url)),
    };
}

export function findRetrySourceNode(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const queue = connections.filter((connection) => connection.toNodeId === nodeId).map((connection) => connection.fromNodeId);
    const visited = new Set<string>();
    while (queue.length) {
        const id = queue.shift()!;
        if (visited.has(id)) continue;
        visited.add(id);
        const node = nodes.find((item) => item.id === id);
        if (node?.type === CanvasNodeType.Config) return node;
        connections.filter((connection) => connection.toNodeId === id).forEach((connection) => queue.push(connection.fromNodeId));
    }
    return null;
}

export async function resolveMetadataReferences(metadata: CanvasNodeMetadata) {
    if (metadata.generationType !== "edit") return [];
    if (!metadata.references?.length) return null;
    const references = await Promise.all(
        metadata.references.map(async (url, index) => {
            const dataUrl = /^(image|resource):/.test(url) ? await resolveImageUrl(url, "") : url;
            return dataUrl ? { id: `${index}`, name: `reference-${index}.png`, type: "image/png", dataUrl, storageKey: /^(image|resource):/.test(url) ? url : undefined } : null;
        }),
    );
    return references.every(Boolean) ? (references as ReferenceImage[]) : null;
}

export function buildAngleLabel(params: CanvasImageAngleParams) {
    const horizontal = params.horizontalAngle === 0 ? "正面视角" : params.horizontalAngle > 0 ? `向右旋转 ${params.horizontalAngle} 度` : `向左旋转 ${Math.abs(params.horizontalAngle)} 度`;
    const pitch = params.pitchAngle === 0 ? "水平视角" : params.pitchAngle > 0 ? `俯视 ${params.pitchAngle} 度` : `仰视 ${Math.abs(params.pitchAngle)} 度`;
    return `AI 多角度：${horizontal}，${pitch}，镜头距离 ${params.cameraDistance.toFixed(1)}，${params.wideAngle ? "广角" : "标准"}镜头`;
}

export async function commitImageResult(host: CanvasGenerationHost, input: {
    nodeId: string;
    task: CanvasImageTask;
    startedAt: number;
    fallbackSize: { width: number; height: number };
    clientTaskId?: string;
    generation?: AssetGenerationInfo;
    active: () => boolean;
    mirrorId?: (nodes: CanvasNodeData[]) => string | undefined;
    batchRootId?: string;
    connect: boolean;
}) {
    if (!input.active()) return;
    await applyGenerationTaskResultToNodes({
        runtime: host.generationRuntime,
        nodeId: input.nodeId,
        canvasId: host.projectId,
        task: input.task,
        kind: "image",
        generation: withGenerationDuration(input.generation, Date.now() - input.startedAt),
        nodesRef: host.nodesRef,
        setNodes: host.setNodes,
        connectionsRef: host.connectionsRef,
        setConnections: host.setConnections,
        commitNodes: (nodes, ready) => {
            if (!input.active()) return nodes;
            let next = applyCanvasImageTaskUpdate(nodes, input.nodeId, ready, input.startedAt, input.fallbackSize, input.clientTaskId, host.nodeTaskRunsRef.current.get(input.nodeId)?.previousMedia, host.projectId);
            const mirrorId = input.mirrorId?.(nodes);
            if (mirrorId) next = applyCanvasImageTaskUpdate(next, mirrorId, ready, input.startedAt, input.fallbackSize, undefined, host.nodeTaskRunsRef.current.get(input.nodeId)?.previousMedia, host.projectId);
            return next;
        },
        commitConnections: (connections, ready) => input.active() && input.connect ? applyCanvasImageTaskConnections(connections, input.nodeId, ready, input.batchRootId) : connections,
    });
}
