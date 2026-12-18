import { isolateCopiedNodeMetadata, nextCopiedNodeTitle } from "@/lib/canvas/canvas-node-copy";
import { CONFIG_REFERENCE_PATTERN } from "../components/canvas-config-composer";
import { applyBatchPrimary } from "./canvas-node-helpers";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type Position } from "@/types/canvas";

export type CanvasClipboard = {
    token: string;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
};

export const CANVAS_CLIPBOARD_TYPE = "application/x-mfncanvas-nodes";
const NODE_STATUS_SUCCESS = "success" as const;
export const EMPTY_BATCH_METADATA = {
    isBatchRoot: undefined,
    batchRootId: undefined,
    batchChildIds: undefined,
    primaryImageId: undefined,
    imageBatchExpanded: undefined,
    batchUsesReferenceImages: undefined,
};

/** 从选中节点（含分组子节点）构建剪贴板数据。 */
export function buildCanvasClipboard(nodes: CanvasNodeData[], connections: CanvasConnection[], selectedIds: Set<string>, token: string): CanvasClipboard | null {
    if (!selectedIds.size) return null;
    const copiedIds = new Set(selectedIds);
    nodes.forEach((node) => {
        if (node.type !== CanvasNodeType.Group || !selectedIds.has(node.id)) return;
        nodes.forEach((child) => {
            if (child.metadata?.groupId === node.id) copiedIds.add(child.id);
        });
    });

    const copiedNodes = nodes
        .filter((node) => copiedIds.has(node.id))
        .map((node) => ({
            ...node,
            position: { ...node.position },
            metadata: node.metadata ? { ...node.metadata } : undefined,
        }));
    if (!copiedNodes.length) return null;

    return {
        token,
        nodes: copiedNodes,
        connections: connections.filter((connection) => copiedIds.has(connection.fromNodeId) && copiedIds.has(connection.toNodeId)).map((connection) => ({ ...connection })),
    };
}

/** 把剪贴板节点重新映射到画布中心并生成新的节点/连线。 */
export function buildPastedCanvasNodes(clipboard: CanvasClipboard, center: Position) {
    const bounds = clipboard.nodes.reduce(
        (acc, node) => ({
            left: Math.min(acc.left, node.position.x),
            top: Math.min(acc.top, node.position.y),
            right: Math.max(acc.right, node.position.x + node.width),
            bottom: Math.max(acc.bottom, node.position.y + node.height),
        }),
        { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity },
    );
    const dx = center.x - (bounds.left + bounds.right) / 2;
    const dy = center.y - (bounds.top + bounds.bottom) / 2;
    const idMap = new Map<string, string>();
    const existingTitles = clipboard.nodes.map((node) => node.title);
    const nextNodes = clipboard.nodes.map((node, index) => {
        const id = `${node.type}-${Date.now()}-${index}-${Math.random().toString(36).slice(2, 7)}`;
        idMap.set(node.id, id);
        const draft = {
            ...node,
            id,
            position: {
                x: node.position.x + dx,
                y: node.position.y + dy,
            },
        };
        return {
            ...draft,
            title: nextCopiedNodeTitle(node.title, existingTitles),
            metadata: node.metadata ? isolateCopiedNodeMetadata(draft, idMap) : undefined,
        };
    });

    const remapId = (id: string) => idMap.get(id) ?? id;
    const pastedNodes = nextNodes.map((node) => {
        const batch = node.metadata;
        if (batch?.batchRootId) batch.batchRootId = idMap.get(batch.batchRootId);
        if (batch?.isBatchRoot) {
            const childIds = batch.batchChildIds?.flatMap((id) => idMap.get(id) ?? []) ?? [];
            if (childIds.length) {
                batch.batchChildIds = childIds;
                batch.primaryImageId = batch.primaryImageId ? idMap.get(batch.primaryImageId) : undefined;
                batch.imageBatchExpanded = true;
                if (!batch.primaryImageId) {
                    const primary = nextNodes.find((item) => childIds.includes(item.id) && item.metadata?.content);
                    if (primary) Object.assign(node, applyBatchPrimary(node, primary));
                    else Object.assign(batch, { content: undefined, storageKey: undefined });
                }
            } else {
                Object.assign(batch, EMPTY_BATCH_METADATA);
            }
        }
        const groupId = node.metadata?.groupId;
        const nextGroupId = groupId ? idMap.get(groupId) : undefined;
        const metadata = node.metadata;
        if (metadata) {
            for (const key of ["firstFrameNodeId", "lastFrameNodeId", "videoStartFrameNodeId", "videoEndFrameNodeId", "referenceAudioNodeId", "mimoVoiceCloneAudioNodeId"] as const) {
                const id = metadata[key];
                if (id) metadata[key] = remapId(id);
            }
            if (metadata.klingImageNodeIds) metadata.klingImageNodeIds = metadata.klingImageNodeIds.map(remapId);
            if (metadata.klingMultiPrompt) {
                metadata.klingMultiPrompt = metadata.klingMultiPrompt.map((item) => (item.textNodeId ? { ...item, textNodeId: remapId(item.textNodeId) } : item));
            }
            if (metadata.klingElementList) {
                metadata.klingElementList = metadata.klingElementList.map((item) => (item.nodeIds ? { ...item, nodeIds: item.nodeIds.map(remapId) } : item));
            }
            if (metadata.composerContent) {
                metadata.composerContent = metadata.composerContent.replace(CONFIG_REFERENCE_PATTERN, (_, id: string) => "@[node:" + remapId(id) + "]");
            }
        }
        if (!groupId || nextGroupId) return nextGroupId ? { ...node, metadata: { ...node.metadata, groupId: nextGroupId } } : node;
        return { ...node, metadata: { ...node.metadata, groupId: undefined } };
    });

    const nextConnections = clipboard.connections.flatMap((connection, index) => {
        const fromNodeId = idMap.get(connection.fromNodeId);
        const toNodeId = idMap.get(connection.toNodeId);
        if (!fromNodeId || !toNodeId) return [];
        return [
            {
                ...connection,
                id: `conn-${Date.now()}-${index}-${Math.random().toString(36).slice(2, 7)}`,
                fromNodeId,
                toNodeId,
            },
        ];
    });

    return { pastedNodes, nextConnections };
}
