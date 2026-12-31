import { nodeMediaTools } from "@/features/canvas/editor/media-tools";
import { nodeSupportsVariant } from "@/features/canvas/editor/node-registry";
import { STACK_MAX_COUNT, STACK_MIN_COUNT, expandNodesWithStackMembers, isStackGroupNode, isStackableNode } from "@/features/canvas/lib/canvas-stack";
import { CanvasNodeType, type CanvasNodeData, type ContextMenuState } from "@/shared/types/canvas";

function hasBakedColorGradePayload(node?: CanvasNodeData | null): boolean {
    if (!node || node.type !== CanvasNodeType.ColorGrade) return false;
    const extra = (node.metadata || {}) as Record<string, unknown>;
    return Boolean(
        node.metadata?.content ||
            node.metadata?.storageKey ||
            node.metadata?.previewContent ||
            (typeof extra.resultDataUrl === "string" && extra.resultDataUrl.trim()),
    );
}

function hasMediaPayload(node?: CanvasNodeData | null): boolean {
    if (!node) return false;
    if (hasBakedColorGradePayload(node)) return true;
    const isMediaType =
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.MediaConversion ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio;
    return Boolean(isMediaType && (node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent));
}

type CanvasContextMenuDerivedState = {
    isImage: boolean;
    isText: boolean;
    isNote: boolean;
    isStack: boolean;
    canCreateStack: boolean;
    hasImageContent: boolean;
    hasTextContent: boolean;
    hasMediaUrl: boolean;
    canPreview: boolean;
    canSaveAsset: boolean;
    canSendToAgent: boolean;
    canCreateVariant: boolean;
    canGenerateImageFromText: boolean;
    canCopyTextContent: boolean;
    versionCount: number;
    downloadableSelectionCount: number;
    canBatchDownload: boolean;
};

/**
 * 右键菜单纯只读状态派生（集中脱离页面装配层，避免 canvas-page-overlays 膨胀并支持纯单测）。
 */
export function deriveCanvasContextMenuState(input: {
    menu: ContextMenuState | null;
    node: CanvasNodeData | null;
    nodes: readonly CanvasNodeData[];
    selectedNodeIds: ReadonlySet<string>;
}): CanvasContextMenuDerivedState {
    const { menu, node, nodes, selectedNodeIds } = input;
    const isImage = node?.type === CanvasNodeType.Image || node?.type === CanvasNodeType.Panorama;
    const isText = node?.type === CanvasNodeType.Text;
    const isNote = node?.type === CanvasNodeType.Note;
    const isStack = isStackGroupNode(node);
    const stackableSelectedCount = nodes.reduce(
        (count, item) => (selectedNodeIds.has(item.id) && isStackableNode(item, nodes) ? count + 1 : count),
        0,
    );
    const canCreateStack = stackableSelectedCount >= STACK_MIN_COUNT && stackableSelectedCount <= STACK_MAX_COUNT;
    const hasImageContent = Boolean(
        isImage && (node?.metadata?.content || node?.metadata?.storageKey || node?.metadata?.previewContent),
    );
    const hasTextContent = Boolean((isText || isNote) && node?.metadata?.content?.trim());
    const hasMediaUrl = Boolean(
        node &&
            (hasBakedColorGradePayload(node) ||
                ((node.type === CanvasNodeType.Image ||
                    node.type === CanvasNodeType.Panorama ||
                    node.type === CanvasNodeType.MediaConversion ||
                    node.type === CanvasNodeType.Video ||
                    node.type === CanvasNodeType.Audio) &&
                    (node.metadata?.content || node.metadata?.storageKey))),
    );
    const canPreview = Boolean(node && nodeMediaTools(node).preview);
    const canSaveAsset = Boolean(node && ((isText && hasTextContent) || hasMediaUrl));
    const versionCount = node?.metadata?.mediaVersions?.length || 0;
    const canSendToAgent = Boolean(
        node &&
            (isStack ||
                (node.type !== CanvasNodeType.Group &&
                    node.type !== CanvasNodeType.Note &&
                    node.type !== CanvasNodeType.Config &&
                    node.type !== CanvasNodeType.Director)),
    );
    // P1-27：单源消费 L1 注册表 supportsVariant，排除锚点卡、调色、预处理、导演台、便笺与分组节点。
    const canCreateVariant = Boolean(node?.metadata && nodeSupportsVariant(node.type));
    const selectedTargets = expandNodesWithStackMembers(
        nodes,
        nodes.filter((item) => selectedNodeIds.has(item.id)),
    );
    const downloadableSelectionCount = selectedTargets.reduce(
        (count, item) => (hasMediaPayload(item) ? count + 1 : count),
        0,
    );
    const nodeTargets = node ? expandNodesWithStackMembers(nodes, [node]) : [];
    const nodeHasMedia = nodeTargets.some((item) => hasMediaPayload(item));
    const canBatchDownload = Boolean(
        (menu?.type === "node" && ((selectedNodeIds.size >= 2 && downloadableSelectionCount > 0) || nodeHasMedia)) ||
            (menu?.type === "canvas" && selectedNodeIds.size >= 2 && downloadableSelectionCount > 0),
    );

    return {
        isImage,
        isText,
        isNote,
        isStack,
        canCreateStack,
        hasImageContent,
        hasTextContent,
        hasMediaUrl,
        canPreview,
        canSaveAsset,
        canSendToAgent,
        canCreateVariant,
        canGenerateImageFromText: Boolean(isText && hasTextContent),
        canCopyTextContent: hasTextContent,
        versionCount,
        downloadableSelectionCount,
        canBatchDownload,
    };
}
