import { imageReferenceLabel } from "@/lib/image-reference-prompt";
import { CanvasNodeType, type CanvasAssistantReference, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";
import { isCanvasImageNodeType } from "./canvas-panorama";

export function canvasSkillMentionToken(skillId: string) {
    return `@[skill:${skillId}]`;
}

export function composePromptWithSkillMentions(text: string, skills: ReadonlyArray<{ id: string }>) {
    const prefix = skills.map((skill) => canvasSkillMentionToken(skill.id)).join(" ");
    const body = text.trim();
    if (!prefix) return body;
    if (!body) return prefix;
    return `${prefix} ${body}`;
}

export type CanvasResourceKind = "image" | "video" | "audio" | "text";

export type CanvasResourceReference = {
    id: string;
    nodeId: string;
    kind: CanvasResourceKind;
    label: string;
    title: string;
    previewUrl?: string;
    previewSource?: string;
    storageKey?: string;
    mimeType?: string;
    text?: string;
    active: boolean;
};

export function canvasNodePrompt(node: CanvasNodeData) {
    if (node.type === CanvasNodeType.Text) return String(node.metadata?.content || "").trim();
    return String(node.metadata?.composerContent || "").trim();
}

export function assistantReferenceContentFromNode(node: CanvasNodeData): Partial<CanvasAssistantReference> | null {
    const content = node.metadata?.content;
    if (node.type === CanvasNodeType.Text) {
        const text = canvasNodePrompt(node);
        return text ? { text } : null;
    }
    if (!content) return null;
    if (isCanvasImageNodeType(node.type)) return { dataUrl: content, url: undefined, storageKey: node.metadata!.storageKey, mimeType: node.metadata!.mimeType };
    if (node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) return { dataUrl: undefined, url: content, storageKey: node.metadata!.storageKey, mimeType: node.metadata!.mimeType };
    return null;
}

export function buildCanvasResourceReferences(nodes: CanvasNodeData[], connections: CanvasConnection[], contextNodeId?: string | null) {
    const contextNodes = contextNodeId ? getMentionResourceNodes(contextNodeId, nodes, connections) : [];
    const globalReferences = labelResourceNodes(nodes.filter(isCanvasReferenceNode), false);
    const activeByNodeId = new Map(labelResourceNodes(contextNodes, true).map((reference) => [reference.nodeId, reference]));
    return globalReferences.map((reference) => activeByNodeId.get(reference.nodeId) || reference);
}

export function buildAllCanvasResourceReferences(nodes: CanvasNodeData[]) {
    return labelResourceNodes(nodes.filter(isCanvasReferenceNode), true);
}

export function buildNodeMentionReferences(node: CanvasNodeData, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    return labelResourceNodes(getMentionResourceNodes(node.id, nodes, connections), true);
}

export function getMentionResourceNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const configInputs = getConnectedConfigResourceNodes(nodeId, nodes, connections);
    if (configInputs.length) return configInputs;
    const ownInputs = getContextResourceNodes(nodeId, nodes, connections);
    if (ownInputs.length) return ownInputs;
    const node = nodes.find((item) => item.id === nodeId);
    return node && isCanvasReferenceNode(node) ? [node] : [];
}

export function getGenerationResourceNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const configInputs = getConnectedConfigResourceNodes(nodeId, nodes, connections);
    if (configInputs.length) return configInputs;
    const ownInputs = getContextResourceNodes(nodeId, nodes, connections);
    if (ownInputs.length) return ownInputs;
    return [];
}

export function getContextResourceNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    return connections
        .filter((connection) => connection.toNodeId === nodeId)
        .sort((left, right) => (left.referenceOrder ?? Number.MAX_SAFE_INTEGER) - (right.referenceOrder ?? Number.MAX_SAFE_INTEGER))
        .map((connection) => nodes.find((node) => node.id === connection.fromNodeId))
        .filter((node): node is CanvasNodeData => Boolean(node && isCanvasReferenceNode(node)));
}

/** 新建结果节点的参考边：默认只复制上游；includeSource 时再接上来源自身。 */
export function generationResultReferenceConnections(
    sourceNodeId: string,
    targetNodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
    createId: () => string,
    options?: { includeSource?: boolean },
): CanvasConnection[] {
    if (!sourceNodeId || sourceNodeId === targetNodeId) return [];
    const existing = new Set(connections.filter((connection) => connection.toNodeId === targetNodeId).map((connection) => connection.fromNodeId));
    const upstream = getMentionResourceNodes(sourceNodeId, nodes, connections).filter((node) => node.id !== sourceNodeId && node.id !== targetNodeId && !existing.has(node.id));
    const source = options?.includeSource ? nodes.find((node) => node.id === sourceNodeId) : undefined;
    const seen = new Set<string>();
    return [...upstream, ...(source && !existing.has(source.id) ? [source] : [])].filter((node) => {
        if (seen.has(node.id)) return false;
        seen.add(node.id);
        return true;
    }).map((node, index) => ({ id: createId(), fromNodeId: node.id, toNodeId: targetNodeId, referenceOrder: index }));
}

export function copyIncomingResourceConnections(sourceNodeId: string, targetNodeId: string, connections: CanvasConnection[], createId: () => string): CanvasConnection[] {
    if (!sourceNodeId || sourceNodeId === targetNodeId) return [];
    return connections
        .filter((connection) => connection.toNodeId === sourceNodeId)
        .map((connection) => ({
            id: createId(),
            fromNodeId: connection.fromNodeId,
            toNodeId: targetNodeId,
            ...(connection.referenceOrder === undefined ? {} : { referenceOrder: connection.referenceOrder }),
        }));
}

export function setNodeReferenceOrder(connections: CanvasConnection[], nodeId: string, orderedIds: string[]) {
    const ranks = new Map(orderedIds.map((id, index) => [id, index]));
    return connections.map((connection) => {
        const referenceOrder = connection.toNodeId === nodeId ? ranks.get(connection.fromNodeId) : undefined;
        return referenceOrder === undefined || referenceOrder === connection.referenceOrder ? connection : { ...connection, referenceOrder };
    });
}

export function getConnectedConfigResourceNodes(nodeId: string, nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const configConnection = connections.find((connection) => connection.fromNodeId === nodeId && nodes.find((node) => node.id === connection.toNodeId)?.type === CanvasNodeType.Config);
    if (!configConnection) return [];
    return getContextResourceNodes(configConnection.toNodeId, nodes, connections).filter((node) => node.id !== nodeId);
}

function labelResourceNodes(nodes: CanvasNodeData[], active: boolean) {
    const counts: Record<CanvasResourceKind, number> = { image: 0, video: 0, audio: 0, text: 0 };
    return nodes.flatMap((node): CanvasResourceReference[] => {
        const kind = resourceKind(node);
        if (!kind) return [];
        const index = counts[kind]++;
        const label = canvasResourceLabel(kind, index);
        return [
            {
                id: node.id,
                nodeId: node.id,
                kind,
                label,
                title: node.title || label,
                previewUrl: node.metadata?.content,
                previewSource: `${node.metadata?.primaryImageId || ""}:${node.metadata?.imageTaskResultId || ""}:${node.metadata?.storageKey || node.metadata?.content || ""}`,
                storageKey: node.metadata?.storageKey,
                mimeType: node.metadata?.mimeType,
                text: node.type === CanvasNodeType.Text ? canvasNodePrompt(node) || undefined : undefined,
                active,
            },
        ];
    });
}

export function canvasResourceLabel(kind: CanvasResourceKind, index: number) {
    if (kind === "image") return imageReferenceLabel(index);
    if (kind === "video") return `视频${index + 1}`;
    if (kind === "audio") return `音频${index + 1}`;
    return `文本${index + 1}`;
}

export function isCanvasReferenceNode(node: CanvasNodeData) {
    return Boolean(resourceKind(node));
}

function resourceKind(node: CanvasNodeData): CanvasResourceKind | null {
    if (isCanvasImageNodeType(node.type) && node.metadata?.content) return "image";
    if (node.type === CanvasNodeType.Video && node.metadata?.content) return "video";
    if (node.type === CanvasNodeType.Audio && node.metadata?.content) return "audio";
    if (node.type === CanvasNodeType.Text && canvasNodePrompt(node)) return "text";
    return null;
}
