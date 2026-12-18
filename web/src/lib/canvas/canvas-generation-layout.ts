import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

type ReplaceableMediaType = typeof CanvasNodeType.Image | typeof CanvasNodeType.Video | typeof CanvasNodeType.Audio;

export function canGenerateImageInPlace(sourceNode: CanvasNodeData | undefined, outputCount = 1) {
    return canGenerateMediaInPlace(sourceNode, CanvasNodeType.Image, outputCount);
}

export function canGenerateMediaInPlace(sourceNode: CanvasNodeData | undefined, mediaType: ReplaceableMediaType, outputCount = 1) {
    if (sourceNode?.type !== mediaType) return false;
    if (sourceNode.metadata?.generationResultPlacement) return sourceNode.metadata.generationResultPlacement === "replace-node";
    if (!sourceNode.metadata?.content && !sourceNode.metadata?.storageKey) return true;
    // 单张重新生成已有生成结果时原位产出新版本，旧结果进入节点版本历史；多张输出仍新建结果组。
    return outputCount <= 1 && isGeneratedMediaResult(sourceNode);
}

function isGeneratedMediaResult(node: CanvasNodeData) {
    const metadata = node.metadata;
    if (metadata?.fileUpload || metadata?.isBatchRoot || metadata?.batchRootId || metadata?.imageLayerGroup || metadata?.imageLayer) return false;
    return Boolean(
        metadata?.taskId
        || metadata?.imageTaskId
        || metadata?.videoTaskId
        || metadata?.audioTaskId
        || metadata?.generationType
        || metadata?.mediaVersions?.some((version) => version.source === "generate"),
    );
}
