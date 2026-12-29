import type { CanvasNodeMetadata } from "@/shared/types/canvas";

/** 媒体替换时清除的任务、派生与旧结果字段，避免旧回执/任务身份/资源绑定残留到新媒体。 */
const REPLACED_MEDIA_RESULT_FIELDS = [
    "assetId",
    "previewContent",
    "taskId",
    "clientTaskId",
    "taskBackend",
    "errorDetails",
    "generationFailure",
    "generationEffectKeys",
    "deliveryReceipt",
    "inputSnapshot",
    "startedAt",
    "durationMs",
    "hasAudio",
    "waveform",
    "waveformVersion",
    "mediaRecipe",
    "originalFileName",
    "videoDraft",
    "videoDraftStage",
    "videoDraftSourceTaskId",
    "videoDraftResolution",
    "videoDraftError",
    "videoDraftReferenceOnly",
    "videoEditOperation",
    "videoEnhance",
    "videoDepth",
    "layerDecomposition",
    "imageLayerWorkflow",
    "experimentalLayerPlan",
    "imageLayer",
    "imageLayerGroup",
    "subtitleEntries",
    "subtitleStyle",
    "videoFrameSourceNodeId",
    "videoFrameTimeMs",
    "isBatchRoot",
    "batchRootId",
    "batchChildIds",
    "batchUsesReferenceImages",
    "primaryImageId",
    "imageBatchExpanded",
    "imageRotation",
    "fileUpload",
    "panoramaFinalPrompt",
    "panoramaProjection",
    "retryWithCurrentImageInputs",
    "generationResultPlacement",
    "currentMediaCandidateIndex",
] as const satisfies readonly (keyof CanvasNodeMetadata)[];

const REPLACED_IMAGE_CONFIG_FIELDS = [
    "model",
    "size",
    "quality",
    "count",
    "imageResolution",
    "imageParameters",
    "transparentBackground",
    "imageOutputFormat",
    "generationType",
    "references",
    "mask",
] as const satisfies readonly (keyof CanvasNodeMetadata)[];

/** 替换上传/素材时构造干净元数据：清掉旧任务与派生结果字段，再写入新媒体字段。 */
export function replaceMediaMetadata(
    previous: CanvasNodeMetadata | undefined,
    media: CanvasNodeMetadata,
    options: { keepPanorama?: boolean; clearGenerationConfig?: boolean } = {},
): CanvasNodeMetadata {
    const next: CanvasNodeMetadata = { ...(previous || {}) };
    for (const key of REPLACED_MEDIA_RESULT_FIELDS) delete next[key];
    if (!options.keepPanorama) delete next.panoramaSourcePrompt;
    if (options.clearGenerationConfig) {
        for (const key of REPLACED_IMAGE_CONFIG_FIELDS) delete next[key];
    }
    return { ...next, ...media };
}
