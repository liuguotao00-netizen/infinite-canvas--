import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { STACK_MIN_COUNT, isStackGroupNode } from "../lib/canvas-stack";
import type { CanvasDocumentPatch } from "../services/canvas-document-commands";

/** 锁定只改 locked；未发生状态转换时不生成历史。 */
export function setNodeLocks(nodes: CanvasNodeData[], ids: ReadonlySet<string>, locked: boolean) {
    let changed = false;
    const next = nodes.map((node) => {
        if (!ids.has(node.id) || Boolean(node.metadata?.locked) === locked) return node;
        changed = true;
        return { ...node, metadata: { ...node.metadata, locked } };
    });
    return changed ? next : nodes;
}

/** 删除主图时同步主资源身份，包括只有 storageKey 的结果。 */
function repairBatch(root: CanvasNodeData, byId: Map<string, CanvasNodeData>, removed: Set<string>): CanvasNodeData {
    const meta = root.metadata;
    if (!meta?.isBatchRoot || !meta.batchChildIds?.some((id) => removed.has(id))) return root;
    const batchChildIds = meta.batchChildIds.filter((id) => !removed.has(id));
    if (meta.primaryImageId && batchChildIds.includes(meta.primaryImageId)) return { ...root, metadata: { ...meta, batchChildIds } };
    const primaryImageId = batchChildIds[0];
    const primary = byId.get(primaryImageId)?.metadata;
    const syncTask = root.type === CanvasNodeType.Image && !meta.clientTaskId;
    return {
        ...root,
        metadata: {
            ...meta, batchChildIds, primaryImageId,
            ...(syncTask ? {
                status: primary?.status,
                taskId: primary?.taskBackend === "workflow" ? undefined : primary?.taskId,
                taskBackend: primary?.taskBackend,
            } : {}),
            content: primary?.content,
            storageKey: primary?.storageKey,
            bytes: primary?.bytes,
            mimeType: primary?.mimeType,
            assetId: primary?.assetId,
            naturalWidth: primary?.naturalWidth,
            naturalHeight: primary?.naturalHeight,
            panoramaProjection: primary?.panoramaProjection,
        },
    };
}

/** 先计算删除闭包。锁定的批次、成员和组关系不可被级联删除暗中改写。 */
export function planNodeDeletion(project: CanvasProject, ids: ReadonlySet<string>): CanvasDocumentPatch | null {
    const byId = new Map(project.nodes.map((node) => [node.id, node]));
    const protectedIds = new Set<string>();
    for (const node of project.nodes) {
        if (!node.metadata?.locked) continue;
        protectedIds.add(node.id);
        if (node.metadata.groupId) protectedIds.add(node.metadata.groupId);
        if (node.metadata.batchRootId) protectedIds.add(node.metadata.batchRootId);
        node.metadata.batchChildIds?.forEach((id) => protectedIds.add(id));
    }
    const removed = new Set<string>();
    for (const id of ids) {
        const node = byId.get(id);
        if (!node || protectedIds.has(id)) continue;
        const children = node.metadata?.batchChildIds ?? [];
        if (children.some((child) => protectedIds.has(child))) continue;
        removed.add(id);
        for (const child of children) if (byId.has(child)) removed.add(child);
        if (isStackGroupNode(node)) {
            for (const member of project.nodes) {
                if (member.type !== CanvasNodeType.Group && member.metadata?.groupId === node.id && !protectedIds.has(member.id)) {
                    removed.add(member.id);
                }
            }
        }
    }
    if (!removed.size) return null;
    for (const node of project.nodes) {
        const children = node.metadata?.batchChildIds;
        if (node.metadata?.isBatchRoot && children?.length && !protectedIds.has(node.id) && children.every((id) => removed.has(id))) removed.add(node.id);
        if (isStackGroupNode(node) && !protectedIds.has(node.id) && !removed.has(node.id)) {
            const remainingCount = project.nodes.filter(
                (member) => member.type !== CanvasNodeType.Group && member.metadata?.groupId === node.id && !removed.has(member.id),
            ).length;
            if (remainingCount < STACK_MIN_COUNT) removed.add(node.id);
        }
    }
    const nodes = project.nodes.filter((node) => !removed.has(node.id)).map((node) => {
        const ungrouped = node.metadata?.groupId && removed.has(node.metadata.groupId)
            ? { ...node, metadata: { ...node.metadata, groupId: undefined, stackOrder: undefined } }
            : node;
        return repairBatch(ungrouped, byId, removed);
    });
    const connections = project.connections.filter((edge) => !removed.has(edge.fromNodeId) && !removed.has(edge.toNodeId));
    let changed = false;
    const chatSessions = project.chatSessions.map((session) => {
        let touched = false;
        const messages = session.messages.map((message) => {
            if (!message.references?.some((ref) => removed.has(ref.id))) return message;
            changed = touched = true;
            const references = message.references.map((ref) => removed.has(ref.id) ? { ...ref, dataUrl: undefined, url: undefined, storageKey: undefined } : ref);
            return { ...message, references };
        });
        return touched ? { ...session, messages } : session;
    });
    return { nodes, ...(connections.length !== project.connections.length ? { connections } : {}), ...(changed ? { chatSessions } : {}) };
}
