import { CanvasNodeType, type CanvasNodeData } from "@/app/(user)/canvas/types";

export type CanvasVideoPreviewReference = {
    src: string;
    storageKey?: string;
};

export function canvasNodeVideoPreviewReference(node: CanvasNodeData): CanvasVideoPreviewReference | null {
    if (node.type !== CanvasNodeType.Video) return null;
    const content = node.metadata?.content || "";
    const generatedPreview = node.metadata?.videoPreview;
    if (generatedPreview?.storageKey || (generatedPreview?.content && generatedPreview.content !== content)) {
        return { src: generatedPreview.content || "", storageKey: generatedPreview.storageKey };
    }
    const explicitPreview = node.metadata?.previewContent || "";
    if (explicitPreview && explicitPreview !== content) return { src: explicitPreview };
    return null;
}

export function canvasNodeVideoPreviewUrl(node: CanvasNodeData) {
    return canvasNodeVideoPreviewReference(node)?.src || "";
}

export function canvasVideoAssetPreviewUrl(videoUrl: string, coverUrl?: string) {
    const explicitCover = coverUrl?.trim() || "";
    if (explicitCover && explicitCover !== videoUrl) return explicitCover;
    return "";
}
