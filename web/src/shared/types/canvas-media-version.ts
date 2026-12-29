/** 画布节点媒体版本历史类型（无环基础层，供 canvas-node.ts 与版本视图复用）。 */

export type CanvasVideoReferenceMode = "text" | "all" | "frames";

/** Original file and immutable pixel-corrected variants; references share the current content/storageKey. */
export type CanvasImageRotation = {
    quarterTurns: 0 | 1 | 2 | 3;
    original: { content: string; storageKey?: string; width: number; height: number; bytes?: number; mimeType?: string };
    variants?: Partial<Record<1 | 2 | 3, { content: string; storageKey: string; width: number; height: number; bytes: number; mimeType: string }>>;
};

/** 媒体字段沿用 metadata 原字段名，资源引用扫描和本地缓存清理可直接识别 storageKey/content。 */
export type CanvasMediaVersionMedia = {
    content?: string;
    storageKey?: string;
    /** 纯预览地址：仅用于展示/全屏预览，不代表可播放或可处理原件。 */
    previewContent?: string;
    mimeType?: string;
    bytes?: number;
    durationMs?: number;
    hasAudio?: boolean;
    waveform?: number[];
    waveformVersion?: number;
    naturalWidth?: number;
    naturalHeight?: number;
    imageRotation?: CanvasImageRotation;
    assetId?: string;
};

export type CanvasMediaVersionGeneration = {
    prompt?: string;
    model?: string;
    channelId?: string;
    logicalModelId?: string;
    size?: string;
    quality?: string;
    imageResolution?: string;
    imageParameters?: string;
    transparentBackground?: string;
    count?: number;
    seconds?: string;
    vquality?: string;
    mode?: string;
    negativePrompt?: string;
    references?: string[];
    mask?: string;
    /** 唯一任务/结果 ID：轮询、恢复与素材归属都只读此字段。 */
    taskId?: string;
    generationSpec?: { prompt?: string } & Record<string, unknown>;
    firstFrameNodeId?: string;
    lastFrameNodeId?: string;
    videoReferenceMode?: CanvasVideoReferenceMode;
    videoEditOperation?: string;
    generateAudio?: string;
    watermark?: string;
    audioVoice?: string;
    audioFormat?: string;
    audioSpeed?: string;
    audioInstructions?: string;
    audioMode?: string;
};

export type CanvasMediaVersionCandidate = {
    outputIndex: number;
    label?: string;
    media: CanvasMediaVersionMedia;
};

export type CanvasMediaVersion = {
    id: string;
    /** 展示为 V1、V2…，按创建顺序递增。 */
    number: number;
    createdAt: string;
    source: "generate" | "upload";
    media: CanvasMediaVersionMedia;
    candidates?: CanvasMediaVersionCandidate[];
    generation?: CanvasMediaVersionGeneration;
    /** 该版本产生时所在节点的前一版本，用于展示创作来源。 */
    parentVersionId?: string;
};
