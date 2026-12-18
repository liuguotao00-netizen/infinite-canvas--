import { resetGenerationTaskMetadata } from "@/lib/canvas/canvas-media-versions";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/types/canvas";

const COPY_TITLE_SUFFIX = /^(.*)_copy(\d+)$/i;

/** 副本不带版本历史与任务身份，媒体节点默认可原位继续生成。 */
export function isolateCopiedNodeMetadata(node: CanvasNodeData, idMap: ReadonlyMap<string, string>): CanvasNodeMetadata {
    const clearMedia = false;
    const metadata = resetGenerationTaskMetadata(
        { ...(node.metadata || {}) },
        clearMedia ? "idle" : node.metadata?.content || node.metadata?.storageKey ? "success" : "idle",
    );
    delete metadata.mediaVersions;
    delete metadata.currentMediaVersionId;
    delete metadata.versionOfNodeId;
    delete metadata.versionLabel;
    delete metadata.versionPrimary;
    delete metadata.batchRootId;
    delete metadata.batchChildIds;
    delete metadata.isBatchRoot;
    delete metadata.primaryImageId;
    delete metadata.imageBatchExpanded;
    delete metadata.batchUsesReferenceImages;
    delete metadata.imageLayerGroup;
    delete metadata.imageLayer;
    metadata.copiedFromNodeId = node.id;
    if (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) {
        metadata.generationResultPlacement = "replace-node";
    }
    const remap = (nodeId: string | undefined) => (nodeId ? idMap.get(nodeId) || nodeId : undefined);
    if (metadata.firstFrameNodeId) metadata.firstFrameNodeId = remap(metadata.firstFrameNodeId);
    if (metadata.lastFrameNodeId) metadata.lastFrameNodeId = remap(metadata.lastFrameNodeId);
    if (metadata.videoStartFrameNodeId) metadata.videoStartFrameNodeId = remap(metadata.videoStartFrameNodeId);
    if (metadata.videoEndFrameNodeId) metadata.videoEndFrameNodeId = remap(metadata.videoEndFrameNodeId);
    if (metadata.referenceAudioNodeId) metadata.referenceAudioNodeId = remap(metadata.referenceAudioNodeId);
    if (metadata.groupId) metadata.groupId = remap(metadata.groupId);
    return metadata;
}

export function nextCopiedNodeTitle(sourceTitle: string, existingTitles: Iterable<string>) {
    const sourceMatch = sourceTitle.match(COPY_TITLE_SUFFIX);
    const baseTitle = (sourceMatch?.[1] || sourceTitle.replace(/ Copy$/i, "")).trim() || sourceTitle.trim() || "未命名节点";
    let maxCopyIndex = 0;
    for (const title of existingTitles) {
        const match = title.match(COPY_TITLE_SUFFIX);
        if (!match || match[1] !== baseTitle) continue;
        const copyIndex = Number(match[2]);
        if (Number.isSafeInteger(copyIndex)) maxCopyIndex = Math.max(maxCopyIndex, copyIndex);
    }
    return `${baseTitle}_copy${maxCopyIndex + 1}`;
}