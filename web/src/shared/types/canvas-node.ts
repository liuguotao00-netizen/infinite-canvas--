import type { AssetCategory } from "./asset";
import type {
    CanvasImageRotation,
    CanvasMediaVersion,
    CanvasVideoReferenceMode,
} from "./canvas-media-version";
import type { ImageParameterValue } from "./image-capability";
import type { MediaRecipe } from "./media-recipe";

export type Position = {
    x: number;
    y: number;
};

export enum CanvasNodeType {
    Image = "image",
    Panorama = "panorama",
    Text = "text",
    Note = "note",
    Character = "character",
    Product = "product",
    Config = "config",
    Video = "video",
    Audio = "audio",
    ColorGrade = "colorgrade",
    MediaConversion = "media-conversion",
    Director = "director",
    Group = "group",
}

/** 卡片与跨画布独立卡库之间的同步策略：pinned 保持画布锁定快照，follow 允许提示并拉取新版。 */
export type CanvasCardSyncPolicy = "pinned" | "follow";

/** 角色卡单套服装定妆照与造型描述。 */
export type CanvasCharacterOutfit = {
    id: string;
    label: string;
    storageKey?: string;
    previewUrl?: string;
    prompt?: string;
};

/** 画布角色/模特档案卡结构化数据（与后端 character_cards.definition_json 对齐）。 */
export type CanvasCharacterCardData = {
    name: string;
    role?: string;
    /** 角色别名列表（剧本/分镜提及同一角色时的别名映射）。 */
    aliases?: string[];
    /** 角色性别（如：女 / 男 / 中性 / 虚构）。 */
    gender?: string;
    /** 角色年龄段（如：青年 18-29岁）。 */
    age?: string;
    /** 性格气质描述。 */
    personality?: string;
    appearance?: string;
    bodyStyle?: string;
    /** 默认服装造型描述（当前未选特定造型说明时回退使用）。 */
    clothing?: string;
    /** 标志道具 / 随身物品。 */
    props?: string;
    consistencyLock?: string;
    /** 三视图 / 多角度生成补充要求。 */
    multiViewPrompt?: string;
    /** 声音画像：语言与口音。 */
    voiceLanguage?: string;
    /** 声音画像：声音年龄感。 */
    voiceAge?: string;
    /** 声音画像：音色气质。 */
    voiceTimbre?: string;
    voiceId?: string;
    voiceName?: string;
    voiceSampleResourceKey?: string;
    voiceSampleUrl?: string;
    selectedOutfitId?: string;
    outfits: CanvasCharacterOutfit[];
};

/** 商品卡单张实拍图/抠图槽位的角度枚举（cutout 为透明底主体槽位）。 */
export type CanvasProductImageAngle = "cutout" | "front" | "side" | "back" | "detail" | "packaging" | "scene";

/** 商品卡单张图片条目。 */
export type CanvasProductImage = {
    id: string;
    angle: CanvasProductImageAngle;
    label?: string;
    storageKey?: string;
    previewUrl?: string;
};

/** 画布商品/SKU 事实卡结构化数据（与后端 product_cards.definition_json 对齐）。 */
export type CanvasProductCardData = {
    name: string;
    /** 外观视觉锁定锚点词（配色、材质、结构、Logo 位置等，强注入下游视觉生成）。 */
    visualAnchor?: string;
    /** 已核对规格与配件清单。 */
    verifiedSpecs?: string;
    /** 核心卖点列表（商品卡弹窗内实时过广告法违禁词检测）。 */
    sellingPoints: string[];
    /** 禁止 AI 编造的声明/功效提醒。 */
    avoidClaims?: string;
    /** 当前勾选参与下游视觉生成的商品图片 ID 顺序列表。 */
    activeImageIds: string[];
    /** 商品实拍与透明主体图片集合（最多 5 张）。 */
    images: CanvasProductImage[];
};

/** 实时调色参数（单位与 CSS filter 一致：百分比 / 度）。 */
export type CanvasColorGrade = {
    brightness: number;
    contrast: number;
    saturate: number;
    hueRotate: number;
    /** 暖调/胶片复古度（0–100%），缺省按 0 处理。 */
    sepia?: number;
    /** 当前命中的影视风格预设 ID（仅用于 UI 高亮回显）。 */
    presetId?: string;
};

/** 浏览器本地图像预处理算法枚举。 */
export type CanvasMediaConversionOperation = "grayscale" | "edge-canny" | "invert-edge" | "sobel";

type CanvasMediaConversionStatus = "idle" | "processing" | "completed" | "stale" | "error";

export type CanvasMediaConversionState = {
    operation: CanvasMediaConversionOperation;
    status: CanvasMediaConversionStatus;
    /** Canny / 白底线稿边缘灵敏度（1–100，默认 50；越大提取越细密）。 */
    edgeSensitivity?: number;
    /** 本地离线处理最大边长（1024 或 2048，默认 1024）。 */
    maxDimension?: 1024 | 2048;
    sourceNodeId?: string;
    sourceFingerprint?: string;
    resultWidth?: number;
    resultHeight?: number;
    errorMessage?: string;
    updatedAt?: string;
};

/** 人像质感微调 5 维档位配置（单源定义，供节点元数据与提示词编译共用）。 */
export type CanvasPortraitTextureSettings = {
    personSceneFusion: "light" | "natural" | "deep";
    lightingFusion: "soft" | "natural" | "atmosphere";
    skin: "clear" | "natural" | "real";
    texture: "soft" | "natural" | "grain";
    sharpness: "soft" | "standard" | "high";
};

/** 表情精调局部重绘与边缘羽化融合元数据（支持异步轮询与页面刷新恢复后精准融合回原图）。 */
export type CanvasPortraitEmotionEdit = {
    sourceNodeId: string;
    characterName: string;
    presetId: string;
    intimacy: number;
    arousal: number;
    label: string;
    faceBox: {
        id: string;
        x: number;
        y: number;
        width: number;
        height: number;
        source: "detected" | "manual";
    };
    editRegion: {
        x: number;
        y: number;
        width: number;
        height: number;
    };
    sourceWidth: number;
    sourceHeight: number;
};

export type CanvasNodeTypeId = CanvasNodeType | `${CanvasNodeType}`;

type CanvasNodeStatus = "idle" | "success" | "loading" | "stopping" | "stopped" | "error";
export type CanvasGenerationMode = "text" | "image" | "video" | "audio";

export type CanvasImageGenerationType = "generation" | "edit";

/** 分组节点 7 色语义背板配色枚举。 */
export type CanvasGroupAccentColor = "blue" | "green" | "violet" | "amber" | "rose" | "teal" | "slate";

/** 分组折叠态视觉文件夹皮肤（默认硬切为 glass 视觉文件夹，compact 为 56px 紧凑条）。 */
export type CanvasGroupFolderStyle = "glass" | "stacked" | "cinema" | "paper" | "midnight" | "compact";
type CanvasGroupKind = "frame" | "stack";

export type CameraControlOptions = {
    enabled: boolean;
    camera: string;
    lens: string;
    focalLength: number;
    aperture: number;
};

export type CanvasGenerationFailure = {
    /** 失败码：审核类失败统一保留稳定码，用于判断重试准入。 */
    code?: string;
    retryable?: boolean;
    /** 审核失败时记录的提示词指纹；提示词变化后才允许重新提交。 */
    promptFingerprint?: string;
};

export type CanvasSubtitleEntry = {
    index: number;
    startMs: number;
    endMs: number;
    text: string;
};

type CanvasSubtitlePosition = "top" | "bottom" | "center";
type CanvasSubtitleHighlightAnimation = "pop" | "wipe" | "none";

export type CanvasSubtitleStyle = {
    fontSize: number;
    color: string;
    position: CanvasSubtitlePosition;
    highlightEnabled: boolean;
    highlightBackgroundColor: string;
    highlightTextColor: string;
    highlightPaddingX: number;
    highlightPaddingY: number;
    highlightRadius: number;
    highlightAnimation: CanvasSubtitleHighlightAnimation;
    maxCharsPerEntry: number;
    autoResegment: boolean;
};

/** 视频画质增强任务参数；重试按这里重建请求，而不是沿用源节点生成配置。 */
export type CanvasVideoEnhanceSettings = {
    sourceNodeId: string;
    model: string;
    resolution: string;
    fps?: number;
    bitrateLevel?: "low" | "medium" | "high";
    bitrate?: number;
};

/** 相对深度视频任务参数，供结果节点重试使用。 */
export type CanvasVideoDepthSettings = {
    sourceNodeId: string;
    model: string;
};

/** 拆层请求身份与画布展开位置分离，恢复任务时沿用同一结果消费流程。 */
export type CanvasLayerDecomposition = {
    sourceNodeId: string;
    canvas?: { width: number; height: number };
};

/** 一次拆分从视觉规划起计时；刷新不续发尚未提交的拆图请求。 */
export type CanvasImageLayerWorkflow = {
    sourceNodeId: string;
    startedAt: string;
    stage: "planning" | "extract";
    total?: number;
    plannerModel: string;
    planningTaskId?: string;
};

type CanvasExperimentalLayerGeneration = {
    prompt: string;
    background: "opaque" | "transparent";
};

/** 普通生图模型逐层提取计划；刷新只恢复已提交任务，不自动提交下一次付费请求。 */
export type CanvasExperimentalLayerPlan = {
    sourceNodeId: string;
    requests: Array<{
        nodeId: string;
        target: string;
        removeFromBackground?: boolean;
        generation?: CanvasExperimentalLayerGeneration;
        extraction?: Record<string, unknown>;
    }>;
    errorSignature?: string;
    composedSignature?: string;
    plannerModel?: string;
    planningTaskId?: string;
    progress?: string;
};

export type CanvasGenerationInputSnapshotEntry = {
    role: "reference" | "source-text" | "first-frame" | "last-frame" | "mask";
    order: number;
    kind: "image" | "video" | "audio" | "text";
    nodeId?: string;
    resourceId?: string;
    resolution: "latest" | "snapshot";
    text?: string;
};

/** 结果产生时消费的有效输入快照：只保存生成语义，布局/标签/临时 URL 不参与。 */
export type CanvasGenerationInputSnapshot = {
    fingerprint: string;
    entries: CanvasGenerationInputSnapshotEntry[];
    prompt: string;
    model?: string;
    parameters?: string;
};

/** 统一交付回执：按物化结果、目标与交付意图独立去重，写入成功但回执丢失时先核对目标。 */
export type CanvasDeliveryReceipt = {
    receiptKey: string;
    sourceKind: "task" | "local-step" | "media-tool";
    taskId?: string;
    stepId?: string;
    outputIndex: number;
    targetNodeId: string;
    intent: "replace" | "append-node" | "append-version" | "layer-group" | "sidecar" | "asset-only" | "message";
    resourceKey?: string;
    versionId?: string;
    createdAt: string;
};

export type CanvasNodeMetadata = {
    inputSnapshot?: CanvasGenerationInputSnapshot;
    deliveryReceipt?: CanvasDeliveryReceipt;
    content?: string;
    /** 纯预览地址：仅用于展示/全屏预览，不代表可播放或可处理原件。 */
    previewContent?: string;
    groupId?: string;
    /** 分组容器形态：frame 为区域画框（默认），stack 为紧凑卡叠。 */
    groupKind?: CanvasGroupKind;
    /** 堆叠内成员有序序号（0 为封面首张，仅 stack 内成员节点使用）。 */
    stackOrder?: number;
    /** 分组节点折叠态标记：折叠时仅隐藏组内子节点渲染与连线，绝不修改或删除子节点数据。 */
    collapsed?: boolean;
    /** 分组/便笺 7 色语义配色。 */
    accentColor?: CanvasGroupAccentColor;
    /** 分组折叠态视觉文件夹外观皮肤。 */
    groupFolderStyle?: CanvasGroupFolderStyle;
    /** 分组节点折叠前保存的展开高度，展开时优先恢复。 */
    expandedHeight?: number;
    composerContent?: string;
    prompt?: string;
    excludeUpstreamText?: boolean;
    status?: CanvasNodeStatus;
    errorDetails?: string;
    /** 审核和其他不可重试错误由任务回执写入，刷新后仍能判定；错误码与提示词指纹同属单一失败状态。 */
    generationFailure?: CanvasGenerationFailure;
    imageSizeSource?: "default" | "user" | "reference";
    fontSize?: number;
    generationMode?: CanvasGenerationMode;
    generationType?: CanvasImageGenerationType;
    retryWithCurrentImageInputs?: boolean;
    model?: string;
    channelId?: string;
    logicalModelId?: string;
    size?: string;
    quality?: string;
    imageResolution?: string;
    /** 强类型声明式图片参数字典（兼容读取历史序列化 JSON 字符串，新建与保存统一写对象）。 */
    imageParameters?: Record<string, ImageParameterValue> | string;
    /** 工作流自定义暴露字段值（键名为 `field:<nodeId>:<fieldName>`）。 */
    workflowFieldValues?: Record<string, unknown>;
    transparentBackground?: string;
    imageOutputFormat?: string;
    count?: number;
    seconds?: string;
    vquality?: string;
    mode?: string;
    negativePrompt?: string;
    generateAudio?: string;
    characterOrientation?: string;
    watermark?: string;
    videoPromptExtend?: string;
    videoOutputFormat?: string;
    videoCameraFixed?: string;
    videoReturnLastFrame?: string;
    /** 视频处理输出帧率设置，存具体整数帧率字符串（如 "24"/"30"/"60"）或报价档位（le30/le60/le120）。 */
    fpsBand?: string;
    audioVoice?: string;
    audioFormat?: string;
    audioSpeed?: string;
    audioInstructions?: string;
    audioMode?: string;
    audioVoiceBindings?: Array<{ characterNodeId: string; audioNodeId: string }>;
    generationSpec?: { prompt?: string } & Record<string, unknown>;
    richText?: { type?: string } & Record<string, unknown>;
    textFormat?: "plain" | "markdown";
    taskUpdatedAt?: string;
    imageLayerGroup?: {
        width?: number;
        height?: number;
        layers: Array<{ nodeId: string; visible: boolean; x?: number; y?: number }>;
        compositeSignature?: string;
        compositeStatus?: "idle" | "ready" | "updating" | "error";
        compositeError?: string;
        incomplete?: { completed: number; total: number; failed: number; missingBackground?: boolean };
    };
    imageLayer?: { groupId?: string; outputIndex?: number; kind?: "base" | "transparent" };
    layerDecomposition?: CanvasLayerDecomposition;
    imageLayerWorkflow?: CanvasImageLayerWorkflow;
    experimentalLayerPlan?: CanvasExperimentalLayerPlan;
    referenceAudioNodeId?: string;
    /** 结构化音频槽位标记：当参考音频来自上游角色卡绑定音色时显式标注。 */
    referenceAudioSlot?: "character-voice";
    references?: string[];
    /** 标注区域编辑持久化蒙版 storageKey。 */
    mask?: string;
    naturalWidth?: number;
    naturalHeight?: number;
    freeResize?: boolean;
    isBatchRoot?: boolean;
    batchRootId?: string;
    batchChildIds?: string[];
    batchUsesReferenceImages?: boolean;
    primaryImageId?: string;
    imageBatchExpanded?: boolean;
    storageKey?: string;
    mimeType?: string;
    bytes?: number;
    durationMs?: number;
    hasAudio?: boolean;
    assetId?: string;
    assetCategory?: AssetCategory;
    assetTags?: string[];
    originalFileName?: string;
    workflowKind?: "scene" | "styleboard" | "portrait-texture" | string;
    /** 角色卡节点结构化档案（仅 CanvasNodeType.Character 使用）。 */
    characterCard?: CanvasCharacterCardData;
    /** 商品卡节点结构化档案（仅 CanvasNodeType.Product 使用）。 */
    productCard?: CanvasProductCardData;
    /** 关联的跨画布独立卡库 ID（分享/跨账号克隆时剥离）。 */
    sourceCardId?: string;
    /** 当前画布卡片快照对应的卡库乐观锁版本。 */
    sourceCardRevision?: number;
    /** 与卡库的同步策略（默认 pinned 锁定当前画布快照）。 */
    cardSyncPolicy?: CanvasCardSyncPolicy;
    /** 人像质感微调 5 维参数。 */
    portraitTexture?: CanvasPortraitTextureSettings;
    /** 表情精调局部重绘与像素融合元数据。 */
    portraitEmotionEdit?: CanvasPortraitEmotionEdit;
    fileUpload?: "uploading" | "error";
    imageRotation?: CanvasImageRotation;
    manualTitle?: boolean;
    locked?: boolean;
    waveform?: number[];
    waveformVersion?: number;
    startedAt?: number;
    clientTaskId?: string;
    generationEffectKeys?: string[];
    taskBackend?: "account" | "workflow";
    /** 唯一任务/结果 ID：轮询、恢复与素材归属都只读此字段。 */
    taskId?: string;
    /** 生成输出的显式序号：素材身份/物化按 taskId + outputIndex 匹配，不从节点 ID 后缀推断。 */
    outputIndex?: number;
    videoDraft?: boolean;
    /** 样片对应的源任务 ID（用于生成成片/续跑）。 */
    videoDraftSourceTaskId?: string;
    /** 视频样片生命周期阶段（样片生成中/样片就绪/成片升级中/成片就绪）。 */
    videoDraftStage?: "draft_generating" | "draft_ready" | "final_generating" | "final_ready";
    /** 样片升级成片时选定/完成的分辨率（如 720p / 1080p / 4k）。 */
    videoDraftResolution?: string;
    /** 样片升成片失败时的错误摘要（原地回滚后展示供重试）。 */
    videoDraftError?: string;
    /** 标记该样片任务为仅参考素材无用户提示词模式（Seedance 2.5 referenceOnly）。 */
    videoDraftReferenceOnly?: boolean;
    /** 视频截帧来源与时间点（仅截帧派生图片节点使用）。 */
    videoFrameSourceNodeId?: string;
    videoFrameTimeMs?: number;
    /** 非破坏性编辑配方：记录原件与本地/AI 步骤，支持从原件重调且不重复调用模型。 */
    mediaRecipe?: MediaRecipe;
    videoEnhance?: CanvasVideoEnhanceSettings;
    videoDepth?: CanvasVideoDepthSettings;
    subtitleEntries?: CanvasSubtitleEntry[];
    subtitleStyle?: CanvasSubtitleStyle;
    firstFrameNodeId?: string;
    /** 当首帧来自多图商品卡时，显式记录所选图片条目 ID。 */
    firstFrameSlotId?: string;
    lastFrameNodeId?: string;
    /** 当尾帧来自多图商品卡时，显式记录所选图片条目 ID。 */
    lastFrameSlotId?: string;
    videoReferenceMode?: CanvasVideoReferenceMode;
    videoEditOperation?: string;
    multiShot?: string;
    shotType?: string;
    cameraControl?: CameraControlOptions;
    panoramaSourcePrompt?: string;
    panoramaFinalPrompt?: string;
    /** 全景投影模式：720° 等距柱状球面（equirectangular）或 360° 柱面（cylinder）。 */
    panoramaProjection?: "equirectangular" | "cylinder";
    /** 无损实时调色节点参数。 */
    colorGrade?: CanvasColorGrade;
    /** 浏览器本地图像预处理节点状态。 */
    mediaConversion?: CanvasMediaConversionState;
    directorProject?: unknown;
    /** 节点内媒体版本历史（最近 30 条展示投影）；切换版本只替换媒体字段，节点 ID 与连线保持不变。 */
    mediaVersions?: CanvasMediaVersion[];
    /** 本地裁剪超过 30 条时暂存的早期版本；版本弹窗登记到服务端成功后从该列表移除，避免裁剪丢父版本。 */
    mediaVersionArchive?: CanvasMediaVersion[];
    currentMediaVersionId?: string;
    /** 当前版本内选择的候选下标（仅 candidates 非空时有效）。 */
    currentMediaCandidateIndex?: number;
    copiedFromNodeId?: string;
    generationResultPlacement?: "replace-node" | "new-version";
    /** Excalidraw 涂鸦草图本地矢量场景标识（关联 scoped-idb-store，支持二次无损续画）。 */
    drawingId?: string;
    /** Excalidraw 涂鸦草图云端矢量场景存储键（server_s3 resource:<id>，支持跨设备/清缓存无损恢复）。 */
    drawingStorageKey?: string;
    drawingRevision?: number;
    drawingShapeCount?: number;
};

export type CanvasDirectorPanorama = {
    edgeId: string;
    sourceNodeId: string;
    imageUrl: string;
    fileName: string;
    projectionMode: "equirectangular" | "backdrop";
};

export type CanvasDirectorCapture = {
    dataUrl: string;
    fileName: string;
};

export type CanvasDirectorVideo = {
    blob: Blob;
    fileName: string;
    width: number;
    height: number;
    durationSeconds: number;
};

/** 节点公共基础结构；按 type 形成判别联合，便于窄化节点类型。 */
type CanvasNodeBase<T extends CanvasNodeType = CanvasNodeType> = {
    id: string;
    type: T;
    title: string;
    position: Position;
    width: number;
    height: number;
    metadata?: CanvasNodeMetadata;
};

/** 按具体 CanvasNodeType 窄化的判别节点辅助类型。 */
export type CanvasNodeOfType<T extends CanvasNodeType> = CanvasNodeBase<T>;

export type CanvasNodeData =
    | CanvasNodeOfType<CanvasNodeType.Image>
    | CanvasNodeOfType<CanvasNodeType.Panorama>
    | CanvasNodeOfType<CanvasNodeType.Text>
    | CanvasNodeOfType<CanvasNodeType.Note>
    | CanvasNodeOfType<CanvasNodeType.Character>
    | CanvasNodeOfType<CanvasNodeType.Product>
    | CanvasNodeOfType<CanvasNodeType.Config>
    | CanvasNodeOfType<CanvasNodeType.Video>
    | CanvasNodeOfType<CanvasNodeType.Audio>
    | CanvasNodeOfType<CanvasNodeType.ColorGrade>
    | CanvasNodeOfType<CanvasNodeType.MediaConversion>
    | CanvasNodeOfType<CanvasNodeType.Director>
    | CanvasNodeOfType<CanvasNodeType.Group>;

/** 判别联合类型守卫：将 CanvasNodeData 窄化为指定 CanvasNodeType 分支。 */
export function isCanvasNodeOfType<T extends CanvasNodeType>(
    node: CanvasNodeData | undefined | null,
    type: T,
): node is Extract<CanvasNodeData, { type: T }> {
    return node?.type === type;
}

export type CanvasConnection = {
    id: string;
    fromNodeId: string;
    toNodeId: string;
    referenceOrder?: number;
};

export type InsertAssetPayload =
    | { kind: "text"; content: string; title: string; assetId?: string; source?: "asset" | "library" }
    | { kind: "image"; dataUrl: string; title: string; storageKey?: string; assetId?: string; width?: number; height?: number; bytes?: number; mimeType?: string; source?: "asset" | "library" }
    | { kind: "video"; url: string; title: string; storageKey?: string; assetId?: string; width?: number; height?: number; bytes?: number; mimeType?: string; source?: "asset" | "library" }
    | { kind: "audio"; url: string; title: string; storageKey?: string; assetId?: string; bytes?: number; mimeType?: string; durationMs?: number; source?: "asset" | "library" };
