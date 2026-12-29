import { CanvasNodeType, type CanvasNodeData, type ContextMenuState } from "@/shared/types/canvas";

function hasMediaPayload(node?: CanvasNodeData | null): boolean {
    if (!node) return false;
    const isMediaType =
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio;
    return Boolean(isMediaType && (node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent));
}

type CanvasContextMenuDerivedState = {
    isImage: boolean;
    isText: boolean;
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
    const hasImageContent = Boolean(
        isImage && (node?.metadata?.content || node?.metadata?.storageKey || node?.metadata?.previewContent),
    );
    const hasTextContent = Boolean(isText && node?.metadata?.content?.trim());
    const hasMediaUrl = Boolean(
        node &&
            (node.type === CanvasNodeType.Image ||
                node.type === CanvasNodeType.Panorama ||
                node.type === CanvasNodeType.Video ||
                node.type === CanvasNodeType.Audio) &&
            (node.metadata?.content || node.metadata?.storageKey),
    );
    const canPreview = Boolean(
        node &&
            (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama || node.type === CanvasNodeType.Video) &&
            (node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent),
    );
    const canSaveAsset = Boolean(node && (hasTextContent || hasMediaUrl));
    const versionCount = node?.metadata?.mediaVersions?.length || 0;
    const canSendToAgent = Boolean(
        node &&
            node.type !== CanvasNodeType.Group &&
            node.type !== CanvasNodeType.Config &&
            node.type !== CanvasNodeType.Director,
    );
    const canCreateVariant = Boolean(
        node?.metadata && node.type !== CanvasNodeType.Group && node.type !== CanvasNodeType.Director,
    );
    const downloadableSelectionCount = nodes.reduce(
        (count, item) => (selectedNodeIds.has(item.id) && hasMediaPayload(item) ? count + 1 : count),
        0,
    );
    const nodeHasMedia = hasMediaPayload(node);
    const canBatchDownload = Boolean(
        (menu?.type === "node" && ((selectedNodeIds.size >= 2 && downloadableSelectionCount > 0) || nodeHasMedia)) ||
            (menu?.type === "canvas" && selectedNodeIds.size >= 2 && downloadableSelectionCount > 0),
    );

    return {
        isImage,
        isText,
        hasImageContent,
        hasTextContent,
        hasMediaUrl,
        canPreview,
        canSaveAsset,
        canSendToAgent,
        canCreateVariant,
        canGenerateImageFromText: hasTextContent,
        canCopyTextContent: hasTextContent,
        versionCount,
        downloadableSelectionCount,
        canBatchDownload,
    };
}
