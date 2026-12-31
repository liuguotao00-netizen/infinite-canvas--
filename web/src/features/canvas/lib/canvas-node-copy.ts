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
    /** 仅参数变体等显式场景清空已生成的媒体结果；常规复制/粘贴默认保留媒体内容。 */
    clearMediaResult?: boolean;
    /** 剪贴板复制粘贴同步剥离原图区域编辑蒙版与悬空 edit 状态，避免新副本意外带着旧蒙版重绘。 */
    stripEditMask?: boolean;
};

/** 剪贴板复制预处理：保留持久化媒体结果（仅清理不可跨会话复用的瞬态 blob:），剥离任务/版本/草稿与编辑蒙版。 */
export function prepareCanvasNodeForClipboard(node: CanvasNodeData, idMap: ReadonlyMap<string, string> = new Map()): CanvasNodeData {
    if (!node.metadata) {
        return { ...node, position: { ...node.position }, metadata: undefined };
    }
    const metadata = isolateCopiedNodeMetadata(node, idMap, { stripEditMask: true });
    const isMediaNode =
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.MediaConversion ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio;
    // 未落库的本地临时 blob: URL 跨刷新或跨标签页必然失效；仅有此类瞬态内容时清空防裂图，持久化资源完整保留。
    if (isMediaNode && !metadata.storageKey && typeof metadata.content === "string" && metadata.content.startsWith("blob:")) {
        delete metadata.content;
        metadata.status = "idle";
        if (node.type === CanvasNodeType.MediaConversion && metadata.mediaConversion) {
            metadata.mediaConversion = { ...metadata.mediaConversion, status: "idle", errorMessage: undefined };
        }
    }
    return {
        ...node,
        position: { ...node.position },
        metadata,
    };
}

/** 副本不带版本历史与任务身份；默认保留媒体结果，参数变体可显式传入 clearMediaResult 清除。 */
export function isolateCopiedNodeMetadata(
    node: CanvasNodeData,
    idMap: ReadonlyMap<string, string>,
    options: IsolateCopiedNodeMetadataOptions = {},
): CanvasNodeMetadata {
    const clearMedia = options.clearMediaResult === true;
    const stripEditMask = clearMedia || options.stripEditMask === true;
    // 深拷贝嵌套对象（锚点卡、调色、图片参数、导演台项目等），防止新旧节点共享可变引用。
    const clonedSource = node.metadata ? structuredClone(node.metadata) : {};
    const metadata = resetGenerationTaskMetadata(
        clonedSource,
        clearMedia ? "idle" : node.metadata?.content || node.metadata?.storageKey ? "success" : "idle",
    );
    const isMediaNode =
        node.type === CanvasNodeType.Image ||
        node.type === CanvasNodeType.Panorama ||
        node.type === CanvasNodeType.Video ||
        node.type === CanvasNodeType.Audio;
    if (clearMedia && isMediaNode) {
        for (const field of COPIED_MEDIA_RESULT_FIELDS) delete metadata[field];
    }
    if (stripEditMask) {
        // 剥离原图区域编辑蒙版与持久化参考图，避免复制到新节点后残留隐藏蒙版或悬空 edit 模式。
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