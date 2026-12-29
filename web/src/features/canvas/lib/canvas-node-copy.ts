import { resetGenerationTaskMetadata } from "@/features/canvas/lib/canvas-media-versions";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";

const COPY_TITLE_SUFFIX = /^(.*)_copy(\d+)$/i;
const COPIED_MEDIA_RESULT_FIELDS = [
    "content",
    "previewContent",
    "imageRotation",
    "storageKey",
    "mimeType",
    "bytes",
    "durationMs",
    "waveform",
    "waveformVersion",
    "hasAudio",
    "naturalWidth",
    "naturalHeight",
    "assetId",
] as const satisfies ReadonlyArray<keyof CanvasNodeMetadata>;

type IsolateCopiedNodeMetadataOptions = {
    /** 剪贴板复制只携带生成配置与引用，不复制已生成的媒体结果。 */
    clearMediaResult?: boolean;
};

/** 剪贴板复制预处理：媒体节点不携带已生成结果，其余字段保留引用关系。 */
export function prepareCanvasNodeForClipboard(node: CanvasNodeData, idMap: ReadonlyMap<string, string> = new Map()): CanvasNodeData {
    return {
        ...node,
        position: { ...node.position },
        metadata: node.metadata ? isolateCopiedNodeMetadata(node, idMap, { clearMediaResult: true }) : undefined,
    };
}

/** 副本不带版本历史与任务身份；默认复制媒体结果，参数变体/剪贴板可显式清除。 */
export function isolateCopiedNodeMetadata(
    node: CanvasNodeData,
    idMap: ReadonlyMap<string, string>,
    options: IsolateCopiedNodeMetadataOptions = {},
): CanvasNodeMetadata {
    const clearMedia = options.clearMediaResult === true;
    const metadata = resetGenerationTaskMetadata(
        { ...(node.metadata || {}) },
        clearMedia ? "idle" : node.metadata?.content || node.metadata?.storageKey ? "success" : "idle",
    );
    const isMediaNode =
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio;
    if (clearMedia) {
        if (isMediaNode) {
            for (const field of COPIED_MEDIA_RESULT_FIELDS) delete metadata[field];
        }
        // 清空媒体结果的副本（如剪贴板跨画布复制粘贴）同步剥离原图蒙版与持久化参考图，避免残留隐藏蒙版或悬空 edit 模式。
        delete metadata.mask;
        delete metadata.references;
        if (metadata.generationType === "edit") delete metadata.generationType;
    }
    // 原节点的提交标记不能证明副本已保存，否则普通保存会把新副本误判为未确认结果并排除。
    delete metadata.generationEffectKeys;
    delete metadata.batchUsesReferenceImages;
    delete metadata.mediaVersions;
    delete metadata.mediaVersionArchive;
    delete metadata.currentMediaVersionId;
    delete metadata.batchRootId;
    delete metadata.batchChildIds;
    delete metadata.isBatchRoot;
    delete metadata.primaryImageId;
    delete metadata.imageBatchExpanded;
    delete metadata.imageLayerGroup;
    delete metadata.imageLayer;
    delete metadata.layerDecomposition;
    delete metadata.imageLayerWorkflow;
    delete metadata.experimentalLayerPlan;
    delete metadata.videoDraft;
    delete metadata.videoDraftStage;
    delete metadata.videoDraftSourceTaskId;
    delete metadata.videoDraftResolution;
    delete metadata.videoDraftError;
    delete metadata.videoDraftReferenceOnly;
    if (clearMedia && node.type === CanvasNodeType.Video) {
        delete metadata.subtitleEntries;
        delete metadata.subtitleStyle;
    }
    metadata.copiedFromNodeId = node.id;
    if (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) {
        metadata.generationResultPlacement = "replace-node";
    }
    const remap = (nodeId: string | undefined) => (nodeId ? idMap.get(nodeId) || nodeId : undefined);
    if (metadata.firstFrameNodeId) metadata.firstFrameNodeId = remap(metadata.firstFrameNodeId);
    if (metadata.lastFrameNodeId) metadata.lastFrameNodeId = remap(metadata.lastFrameNodeId);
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