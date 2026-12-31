import { extractCanvasNodePrimaryVisual } from "./canvas-node-visual";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";

/** 双图 / 多图对比弹窗统一消费的图片条目契约。 */
export type CanvasCompareImageItem = {
    id: string;
    title: string;
    src: string;
    storageKey?: string;
    width?: number;
    height?: number;
    model?: string;
};

/** 判断节点是否具备可用于拉杆对比的图片源（经 L1 注册表单源提取，涵盖普通图、全景图、预处理与角色卡/商品卡）。 */
function isUsableCompareImageNode(node: CanvasNodeData | undefined, excludeNodeId: string): boolean {
    if (!node || node.id === excludeNodeId) return false;
    const visual = extractCanvasNodePrimaryVisual(node);
    return Boolean(visual && (visual.content || visual.previewUrl || visual.storageKey));
}

/** 规范化资源键（兼容 `resource:<id>` 与裸资源 ID）。 */
function normalizeResourceIdentity(value: string | undefined): string {
    const trimmed = value?.trim() || "";
    if (!trimmed) return "";
    return trimmed.startsWith("resource:") ? trimmed.slice("resource:".length).trim() : trimmed;
}

/** 按 `mediaRecipe.source` 在当前画布查找对应的原件图片节点。 */
function findRecipeSourceNode(
    node: CanvasNodeData,
    nodes: readonly CanvasNodeData[],
): CanvasNodeData | null {
    const source = node.metadata?.mediaRecipe?.source;
    if (!source || source.kind !== "image") return null;
    const targetResourceId = normalizeResourceIdentity(source.resourceId);
    const targetLocalKey = source.localKey?.trim() || "";
    if (!targetResourceId && !targetLocalKey) return null;

    for (const candidate of nodes) {
        if (!isUsableCompareImageNode(candidate, node.id)) continue;
        const visual = extractCanvasNodePrimaryVisual(candidate);
        const candidateStorageKey = visual?.storageKey ?? candidate.metadata?.storageKey;
        const candidateContent = visual?.content ?? candidate.metadata?.content;
        const candidateResourceId = normalizeResourceIdentity(candidateStorageKey);
        if (targetResourceId && candidateResourceId && candidateResourceId === targetResourceId) {
            return candidate;
        }
        if (
            targetLocalKey
            && (candidateStorageKey === targetLocalKey || candidateContent === targetLocalKey)
        ) {
            return candidate;
        }
    }
    return null;
}

/**
 * 沿入边 `connections` 按 `referenceOrder` 升序查找最近的上游可用图片节点；
 * 遇到 `Config` 配置节点时自动穿透其上游入边（带防环保护）。
 */
function findUpstreamNodeByConnections(
    rootNodeId: string,
    nodeById: ReadonlyMap<string, CanvasNodeData>,
    connections: readonly CanvasConnection[],
): CanvasNodeData | null {
    const incomingByTarget = new Map<string, CanvasConnection[]>();
    for (const edge of connections) {
        const list = incomingByTarget.get(edge.toNodeId);
        if (list) list.push(edge);
        else incomingByTarget.set(edge.toNodeId, [edge]);
    }

    const visited = new Set<string>([rootNodeId]);
    const queue: string[] = [rootNodeId];

    while (queue.length > 0) {
        const currentId = queue.shift()!;
        const incoming = incomingByTarget.get(currentId);
        if (!incoming?.length) continue;

        const ordered = incoming
            .map((edge, index) => ({
                edge,
                index,
                order: typeof edge.referenceOrder === "number" && Number.isFinite(edge.referenceOrder)
                    ? edge.referenceOrder
                    : Number.MAX_SAFE_INTEGER,
            }))
            .sort((left, right) => left.order - right.order || left.index - right.index);

        for (const { edge } of ordered) {
            const upstream = nodeById.get(edge.fromNodeId);
            if (!upstream || visited.has(upstream.id)) continue;
            if (isUsableCompareImageNode(upstream, rootNodeId)) {
                return upstream;
            }
            if (upstream.type === CanvasNodeType.Config) {
                visited.add(upstream.id);
                queue.push(upstream.id);
            }
        }
    }

    return null;
}

/** 按 `metadata.references` 顺序匹配节点 ID、storageKey 或图片地址。 */
function findReferenceImageNode(
    node: CanvasNodeData,
    nodes: readonly CanvasNodeData[],
    nodeById: ReadonlyMap<string, CanvasNodeData>,
): CanvasNodeData | null {
    const references = node.metadata?.references;
    if (!references?.length) return null;

    for (const rawRef of references) {
        const ref = rawRef?.trim();
        if (!ref) continue;
        const direct = nodeById.get(ref);
        if (direct && isUsableCompareImageNode(direct, node.id)) return direct;

        const refResourceId = normalizeResourceIdentity(ref);
        for (const candidate of nodes) {
            if (!isUsableCompareImageNode(candidate, node.id)) continue;
            const visual = extractCanvasNodePrimaryVisual(candidate);
            const storageKey = visual?.storageKey ?? candidate.metadata?.storageKey;
            const content = visual?.content ?? candidate.metadata?.content;
            const previewContent = visual?.previewUrl ?? candidate.metadata?.previewContent;
            if (
                storageKey === ref
                || content === ref
                || previewContent === ref
                || (refResourceId && normalizeResourceIdentity(storageKey) === refResourceId)
            ) {
                return candidate;
            }
        }
    }
    return null;
}

/**
 * 为单个图片节点解析最近可用的上游原图节点（用于单节点一键「对比原图」）：
 * 1. `metadata.videoFrameSourceNodeId`；
 * 2. `metadata.mediaRecipe` 原件；
 * 3. 入边 `connections`（按 `referenceOrder` 升序，支持穿透 `Config` 节点）；
 * 4. `metadata.references`；
 * 全程自动排除自身与无图节点。
 */
export function resolveUpstreamCompareNode(
    node: CanvasNodeData | null | undefined,
    nodes: readonly CanvasNodeData[],
    connections: readonly CanvasConnection[],
): CanvasNodeData | null {
    if (!node || node.type !== CanvasNodeType.Image) return null;
    if (!node.metadata?.content && !node.metadata?.storageKey && !node.metadata?.previewContent) return null;

    const nodeById = new Map<string, CanvasNodeData>();
    for (const item of nodes) nodeById.set(item.id, item);

    const frameSourceId = node.metadata?.videoFrameSourceNodeId?.trim();
    if (frameSourceId) {
        const frameSource = nodeById.get(frameSourceId);
        if (frameSource && isUsableCompareImageNode(frameSource, node.id)) return frameSource;
    }

    const recipeSource = findRecipeSourceNode(node, nodes);
    if (recipeSource) return recipeSource;

    const connectedSource = findUpstreamNodeByConnections(node.id, nodeById, connections);
    if (connectedSource) return connectedSource;

    return findReferenceImageNode(node, nodes, nodeById);
}

/** 将画布视觉节点转换为双图对比弹窗条目（兼容普通图与锚点卡主视觉图）。 */
export function buildCompareImageItem(node: CanvasNodeData): CanvasCompareImageItem {
    const visual = extractCanvasNodePrimaryVisual(node);
    return {
        id: node.id,
        title: node.title || visual?.label || "图片节点",
        src: visual?.content || visual?.previewUrl || node.metadata?.content || node.metadata?.previewContent || "",
        storageKey: visual?.storageKey ?? node.metadata?.storageKey,
        width: node.metadata?.naturalWidth,
        height: node.metadata?.naturalHeight,
        model: node.metadata?.model,
    };
}
