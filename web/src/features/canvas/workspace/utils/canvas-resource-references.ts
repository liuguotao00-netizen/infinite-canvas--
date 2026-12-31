/**
 * 画布参考资源引用映射工具（L2 工作区工具）：
 * - 多模态展开与主类型判定统一委托 L1 纯域 `generation/domain/node-input-expansion.ts`，
 *   与 `workspace/canvas-generation-context.ts` 保持 100% 单源一致（含角色卡声音画像）。
 */
import { imageReferenceLabel } from "@/shared/lib/image-reference-prompt";
import {
    CanvasNodeType,
    type CanvasAssistantReference,
    type CanvasConnection,
    type CanvasNodeData,
} from "@/shared/types/canvas";
import {
    expandCanvasNodeToInputs,
    readBakedColorGradeMedia,
    readCanonicalNodePrompt,
    resolveColorGradeUpstreamVisual,
    resolveNodePrimaryResourceKind,
    type ExpandedInputKind,
    type NodeResourceLookupContext,
} from "../../generation/domain/node-input-expansion";
import { getAnchorCardActiveImages, normalizeCharacterCardData, normalizeProductCardData } from "../../lib/canvas-anchor-cards";
import { isCanvasImageNodeType } from "./canvas-panorama";

type CanvasResourceKind = ExpandedInputKind;

export type CanvasResourceReference = {
    id: string;
    /** 永远为真实画布节点 ID。 */
    nodeId: string;
    /** 锚点卡展开多槽位时的结构化子槽位标识（如商品图 ID 或 `"character-voice"`）。 */
    slotId?: string;
    /** 真实上游源节点 ID 供断连/替换使用。 */
    sourceNodeId?: string;
    kind: CanvasResourceKind;
    label: string;
    title: string;
    /** 可选自定义引用标记（如区域编辑的 `@区域1`）；省略时回退为 `label`。 */
    mentionToken?: string;
    previewUrl?: string;
    previewSource?: string;
    storageKey?: string;
    mimeType?: string;
    text?: string;
    active: boolean;
};

/** 从参考项 ID 还原真实画布源节点 ID（剥离 `#slotId` 后缀）。 */
export function resolveReferenceSourceNodeId(nodeId: string): string {
    const hashIdx = nodeId.indexOf("#");
    return hashIdx > 0 ? nodeId.slice(0, hashIdx) : nodeId;
}

export function canvasNodePrompt(node: CanvasNodeData) {
    return readCanonicalNodePrompt(node);
}

export function assistantReferenceContentFromNode(
    node: CanvasNodeData,
    context?: NodeResourceLookupContext,
): Partial<CanvasAssistantReference> | null {
    if (node.type === CanvasNodeType.Character || node.type === CanvasNodeType.Product) {
        const activeImages = getAnchorCardActiveImages(node);
        const primary = activeImages[0];
        const text = canvasNodePrompt(node) || undefined;
        if (primary) {
            return {
                dataUrl: primary.previewUrl || undefined,
                url: undefined,
                storageKey: primary.storageKey,
                mimeType: "image/png",
                ...(text ? { text } : {}),
            };
        }
        return text ? { text } : null;
    }
    if (node.type === CanvasNodeType.ColorGrade) {
        const baked = readBakedColorGradeMedia(node);
        if (baked) {
            return {
                dataUrl: baked.content || baked.previewUrl || undefined,
                url: undefined,
                storageKey: baked.storageKey,
                mimeType: baked.mimeType || "image/png",
            };
        }
        if (context?.allNodes?.length && context?.connections?.length) {
            const upstream = resolveColorGradeUpstreamVisual(node, context.allNodes, context.connections);
            if (upstream) {
                return {
                    dataUrl: upstream.visual.content || upstream.visual.previewUrl || undefined,
                    url: undefined,
                    storageKey: upstream.visual.storageKey,
                    mimeType: upstream.visual.mimeType || "image/png",
                };
            }
        }
        return null;
    }
    const content = node.metadata?.content;
    if (node.type === CanvasNodeType.Text) {
        const text = canvasNodePrompt(node);
        return text ? { text } : null;
    }
    if (!content && !node.metadata?.storageKey) return null;
    if (isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.MediaConversion) {
        return {
            dataUrl: content,
            url: undefined,
            storageKey: node.metadata?.storageKey,
            mimeType: node.metadata?.mimeType || "image/png",
        };
    }
    if (node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) {
        return {
            dataUrl: undefined,
            url: content,
            storageKey: node.metadata?.storageKey,
            mimeType: node.metadata?.mimeType,
        };
    }
    return null;
}

export function buildAllCanvasResourceReferences(
    nodes: CanvasNodeData[],
    context?: NodeResourceLookupContext,
) {
    const resolvedContext: NodeResourceLookupContext = {
        allNodes: context?.allNodes ?? nodes,
        connections: context?.connections ?? [],
    };
    return labelResourceNodes(
        nodes.filter((node) => isCanvasReferenceNode(node, resolvedContext)),
        true,
        undefined,
        resolvedContext,
    );
}

/**
 * 专供 Agent 对话面板使用的节点级聚合引用列表（T5.2）：
 * - 后端 `/api/v1/agent/runs` 协议要求 `references[].id` 为真实画布 `node.id`；
 * - 无论多图商品卡激活多少槽位或角色卡有多少造型/音色，每个画布节点严格只产出一枚 `id === node.id`、`nodeId === node.id` 的聚合引用项，
 *   消除重复待定芯片、`Map<nodeId>` 后写覆盖与 DOM 重绘丢标签；
 * - 画布连线生成路径的多槽位 `@图片1..K` 展开仍由 `buildAllCanvasResourceReferences` / `buildNodeMentionReferences` 保持不变。
 */
export function buildAssistantCanvasNodeReferences(
    nodes: readonly CanvasNodeData[],
    context?: NodeResourceLookupContext,
): CanvasResourceReference[] {
    const resolvedContext: NodeResourceLookupContext = {
        allNodes: context?.allNodes ?? nodes,
        connections: context?.connections ?? [],
    };
    const counts: Record<CanvasResourceKind, number> = { image: 0, video: 0, audio: 0, text: 0 };
    const result: CanvasResourceReference[] = [];

    for (const node of nodes) {
        const kind = resolveNodePrimaryResourceKind(node, resolvedContext);
        if (!kind) continue;
        const label = canvasResourceLabel(kind, counts[kind]++);

        if (node.type === CanvasNodeType.Character) {
            const card = normalizeCharacterCardData(node.metadata?.characterCard);
            const activeImage = getAnchorCardActiveImages(node)[0];
            const title = card.name || node.title || "角色卡";
            const text = readCanonicalNodePrompt(node) || undefined;
            result.push({
                id: node.id,
                nodeId: node.id,
                sourceNodeId: node.id,
                kind,
                label,
                title,
                ...(activeImage?.previewUrl !== undefined ? { previewUrl: activeImage.previewUrl } : {}),
                ...(activeImage
                    ? {
                          previewSource: `char:${card.selectedOutfitId || ""}:${activeImage.storageKey || activeImage.previewUrl || ""}`,
                          storageKey: activeImage.storageKey,
                          mimeType: "image/png",
                      }
                    : kind === "audio"
                      ? {
                            previewUrl: card.voiceSampleUrl,
                            storageKey: card.voiceSampleResourceKey,
                            mimeType: "audio/mpeg",
                        }
                      : {}),
                ...(text ? { text } : {}),
                active: true,
            });
            continue;
        }

        if (node.type === CanvasNodeType.Product) {
            const card = normalizeProductCardData(node.metadata?.productCard);
            const activeImage = getAnchorCardActiveImages(node)[0];
            const title = card.name || node.title || "商品卡";
            const text = readCanonicalNodePrompt(node) || undefined;
            result.push({
                id: node.id,
                nodeId: node.id,
                sourceNodeId: node.id,
                kind,
                label,
                title,
                ...(activeImage?.previewUrl !== undefined ? { previewUrl: activeImage.previewUrl } : {}),
                ...(activeImage
                    ? {
                          previewSource: `prod:${activeImage.id}:${activeImage.storageKey || activeImage.previewUrl || ""}`,
                          storageKey: activeImage.storageKey,
                          mimeType: "image/png",
                      }
                    : {}),
                ...(text ? { text } : {}),
                active: true,
            });
            continue;
        }

        const expanded = expandCanvasNodeToInputs(node, {
            allNodes: resolvedContext.allNodes,
            connections: resolvedContext.connections,
            includeColorGrade: true,
            includeMediaConversion: true,
        });
        const primary = expanded.find((item) => item.kind === kind) ?? expanded[0];
        if (!primary) continue;
        const textPayload = primary.kind === "text" ? primary.text : primary.pairedText;
        result.push({
            id: node.id,
            nodeId: node.id,
            sourceNodeId: node.id,
            kind,
            label,
            title: primary.title || node.title || label,
            ...(primary.previewUrl !== undefined ? { previewUrl: primary.previewUrl } : {}),
            ...(primary.previewSource !== undefined ? { previewSource: primary.previewSource } : {}),
            ...(primary.storageKey !== undefined ? { storageKey: primary.storageKey } : {}),
            ...(primary.mimeType !== undefined ? { mimeType: primary.mimeType } : {}),
            ...(textPayload ? { text: textPayload } : {}),
            active: true,
        });
    }

    return result;
}

export function buildNodeMentionReferences(
    node: CanvasNodeData,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
) {
    return labelResourceNodes(
        getMentionResourceNodes(node.id, nodes, connections),
        true,
        node,
        { allNodes: nodes, connections },
    );
}

export function getMentionResourceNodes(
    nodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
) {
    const configInputs = getConnectedConfigResourceNodes(nodeId, nodes, connections);
    if (configInputs.length) return configInputs;
    const ownInputs = getContextResourceNodes(nodeId, nodes, connections);
    if (ownInputs.length) return ownInputs;
    const node = nodes.find((item) => item.id === nodeId);
    return node && isCanvasReferenceNode(node, { allNodes: nodes, connections }) ? [node] : [];
}

export function getGenerationResourceNodes(
    nodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
) {
    const configInputs = getConnectedConfigResourceNodes(nodeId, nodes, connections);
    if (configInputs.length) return configInputs;
    const ownInputs = getContextResourceNodes(nodeId, nodes, connections);
    if (ownInputs.length) return ownInputs;
    return [];
}

export function getContextResourceNodes(
    nodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
) {
    const context: NodeResourceLookupContext = { allNodes: nodes, connections };
    return connections
        .filter((connection) => connection.toNodeId === nodeId)
        .sort((left, right) => (left.referenceOrder ?? Number.MAX_SAFE_INTEGER) - (right.referenceOrder ?? Number.MAX_SAFE_INTEGER))
        .map((connection) => nodes.find((node) => node.id === connection.fromNodeId))
        .filter((node): node is CanvasNodeData => Boolean(node && isCanvasReferenceNode(node, context)));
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
    const existing = new Set(
        connections.filter((connection) => connection.toNodeId === targetNodeId).map((connection) => connection.fromNodeId),
    );
    const upstream = getMentionResourceNodes(sourceNodeId, nodes, connections).filter(
        (node) => node.id !== sourceNodeId && node.id !== targetNodeId && !existing.has(node.id),
    );
    const source = options?.includeSource ? nodes.find((node) => node.id === sourceNodeId) : undefined;
    const seen = new Set<string>();
    return [...upstream, ...(source && !existing.has(source.id) ? [source] : [])]
        .filter((node) => {
            if (seen.has(node.id)) return false;
            seen.add(node.id);
            return true;
        })
        .map((node, index) => ({ id: createId(), fromNodeId: node.id, toNodeId: targetNodeId, referenceOrder: index }));
}

export function copyIncomingResourceConnections(
    sourceNodeId: string,
    targetNodeId: string,
    connections: CanvasConnection[],
    createId: () => string,
): CanvasConnection[] {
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
        return referenceOrder === undefined || referenceOrder === connection.referenceOrder
            ? connection
            : { ...connection, referenceOrder };
    });
}

export function getConnectedConfigResourceNodes(
    nodeId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
) {
    const configConnection = connections.find(
        (connection) =>
            connection.fromNodeId === nodeId &&
            nodes.find((node) => node.id === connection.toNodeId)?.type === CanvasNodeType.Config,
    );
    if (!configConnection) return [];
    return getContextResourceNodes(configConnection.toNodeId, nodes, connections).filter((node) => node.id !== nodeId);
}

function labelResourceNodes(
    nodes: CanvasNodeData[],
    active: boolean,
    targetNode?: CanvasNodeData,
    context?: NodeResourceLookupContext,
) {
    const counts: Record<CanvasResourceKind, number> = { image: 0, video: 0, audio: 0, text: 0 };
    const allNodes = context?.allNodes ?? nodes;
    const connections = context?.connections ?? [];

    return nodes.flatMap((node): CanvasResourceReference[] => {
        const expanded = expandCanvasNodeToInputs(node, {
            allNodes,
            connections,
            targetNode,
            includeColorGrade: true,
            includeMediaConversion: true,
        });
        return expanded.map((item, idx) => {
            const label = canvasResourceLabel(item.kind, counts[item.kind]++);
            const textPayload = item.kind === "text" ? item.text : item.pairedText;
            const refId = expanded.length > 1 && item.slotId ? `${item.nodeId}#${item.slotId}` : idx === 0 ? item.nodeId : `${item.nodeId}#${idx}`;
            return {
                id: refId,
                nodeId: item.nodeId,
                ...(item.slotId ? { slotId: item.slotId } : {}),
                ...(item.sourceNodeId ? { sourceNodeId: item.sourceNodeId } : {}),
                kind: item.kind,
                label,
                title: item.title || label,
                ...(item.previewUrl !== undefined ? { previewUrl: item.previewUrl } : {}),
                ...(item.previewSource !== undefined ? { previewSource: item.previewSource } : {}),
                ...(item.storageKey !== undefined ? { storageKey: item.storageKey } : {}),
                ...(item.mimeType !== undefined ? { mimeType: item.mimeType } : {}),
                ...(textPayload ? { text: textPayload } : {}),
                active,
            };
        });
    });
}

export function canvasResourceLabel(kind: CanvasResourceKind, index: number) {
    if (kind === "image") return imageReferenceLabel(index);
    if (kind === "video") return `视频${index + 1}`;
    if (kind === "audio") return `音频${index + 1}`;
    return `文本${index + 1}`;
}

export function isCanvasReferenceNode(node: CanvasNodeData, context?: NodeResourceLookupContext) {
    return Boolean(resolveNodePrimaryResourceKind(node, context));
}
