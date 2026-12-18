export type Position = {
    x: number;
    y: number;
};

export type ViewportTransform = {
    x: number;
    y: number;
    k: number;
};

export type CanvasBackgroundMode = "dots" | "lines" | "blank";

export enum CanvasNodeType {
    Image = "image",
    Panorama = "panorama",
    Text = "text",
    Config = "config",
    Video = "video",
    Audio = "audio",
    Director = "director",
    Group = "group",
}

export type CanvasNodeTypeId = CanvasNodeType | `${CanvasNodeType}`;

export type CanvasNodeStatus = "idle" | "success" | "loading" | "stopping" | "stopped" | "error";
export type CanvasGenerationMode = "text" | "image" | "video" | "audio";
export type CanvasVideoEditOperation = "extend" | "inpaint" | "replace_element" | "camera_motion" | "style_transfer" | "reference_to_video" | "enhance" | "depth" | "segment";
export type CanvasImageGenerationType = "generation" | "edit";
export type CanvasVideoReferenceMode = "text" | "all" | "frames";

export type CameraControlOptions = {
    enabled: boolean;
    camera: string;
    lens: string;
    focalLength: number;
    aperture: number;
};

export type CanvasNodeMetadata = {
    content?: string;
    groupId?: string;
    composerContent?: string;
    prompt?: string;
    excludeUpstreamText?: boolean;
    status?: CanvasNodeStatus;
    errorDetails?: string;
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
    imageParameters?: string;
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
    audioVoice?: string;
    audioFormat?: string;
    audioSpeed?: string;
    audioInstructions?: string;
    audioMode?: string;
    audioVoiceBindings?: Array<{ characterNodeId: string; audioNodeId: string }>;
    generationSpec?: { prompt?: string } & Record<string, unknown>;
    richText?: { type?: string } & Record<string, unknown>;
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
    imageLayerMaterials?: { status?: string; groupId?: string; error?: string };
    regionMaskNodeId?: string;
    regionBBox?: [number, number, number, number];
    mimoVoiceDesignPrompt?: string;
    mimoVoiceCloneAudioNodeId?: string;
    referenceAudioNodeId?: string;
    references?: string[];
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
    assetCategory?: import("@/lib/asset-category").AssetCategory;
    assetTags?: string[];
    originalFileName?: string;
    taskId?: string;
    workflowKind?: "character" | "scene" | "styleboard" | string;
    layerExtraction?: { sourceResultStorageKey?: string; rejectedTaskId?: string };
    emotionEdit?: { editRegion?: unknown };
    videoPreview?: { content?: string; storageKey?: string };
    previewContent?: string;
    fileUpload?: "uploading" | "error";
    fileUploadProgress?: number;
    /** Original file and immutable pixel-corrected variants; references share the current content/storageKey. */
    imageRotation?: {
        quarterTurns: 0 | 1 | 2 | 3;
        original: { content: string; storageKey?: string; width: number; height: number; bytes?: number; mimeType?: string };
        variants?: Partial<Record<1 | 2 | 3, { content: string; storageKey: string; width: number; height: number; bytes: number; mimeType: string }>>;
    };
    agentGenerationContinuation?: string;
    manualTitle?: boolean;
    waveform?: number[];
    startedAt?: number;
    progress?: number;
    clientTaskId?: string;
    generationEffectKeys?: string[];
    taskBackend?: "account" | "workflow";
    imageTaskId?: string;
    imageTaskResultId?: string;
    audioTaskId?: string;
    audioTaskResultId?: string;
    videoTaskId?: string;
    videoProviderRequestId?: string;
    videoDraft?: boolean;
    videoDraftMode?: boolean;
    videoDraftTaskId?: string;
    videoDraftSourceTaskId?: string;
    extra?: string;
    firstFrameNodeId?: string;
    lastFrameNodeId?: string;
    videoReferenceMode?: CanvasVideoReferenceMode;
    videoEditOperation?: string;
    videoStartFrameNodeId?: string;
    videoEndFrameNodeId?: string;
    multiShot?: string;
    shotType?: string;
    klingImageNodeIds?: string[];
    klingMultiPrompt?: { textNodeId?: string; duration?: string }[];
    klingElementList?: { name?: string; description?: string; nodeIds?: string[] }[];
    cameraControl?: CameraControlOptions;
    panoramaSourcePrompt?: string;
    panoramaFinalPrompt?: string;
    panoramaProjection?: "equirectangular";
    directorProject?: unknown;
    versionOfNodeId?: string;
    versionLabel?: string;
    versionPrimary?: boolean;
    /** 节点内媒体版本历史；切换版本只替换媒体字段，节点 ID 与连线保持不变。 */
    mediaVersions?: CanvasMediaVersion[];
    currentMediaVersionId?: string;
    copiedFromNodeId?: string;
    generationResultPlacement?: "replace-node" | "new-version";
};

/** 媒体字段沿用 metadata 原字段名，资源引用扫描和本地缓存清理可直接识别 storageKey/content。 */
export type CanvasMediaVersionMedia = Pick<
    CanvasNodeMetadata,
    "content" | "storageKey" | "previewContent" | "mimeType" | "bytes" | "durationMs" | "hasAudio" | "waveform" | "naturalWidth" | "naturalHeight" | "videoPreview" | "imageRotation" | "assetId"
>;

export type CanvasMediaVersionGeneration = Pick<CanvasNodeMetadata, "prompt" | "model" | "size" | "quality" | "seconds" | "references" | "taskId">;

export type CanvasMediaVersion = {
    id: string;
    /** 展示为 V1、V2…，按创建顺序递增。 */
    number: number;
    createdAt: string;
    source: "generate" | "upload";
    media: CanvasMediaVersionMedia;
    generation?: CanvasMediaVersionGeneration;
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

export type CanvasNodeData = {
    id: string;
    type: CanvasNodeType;
    title: string;
    position: Position;
    width: number;
    height: number;
    metadata?: CanvasNodeMetadata;
};

export type CanvasConnection = {
    id: string;
    fromNodeId: string;
    toNodeId: string;
    referenceOrder?: number;
};

export type CanvasAssistantReference = {
    id: string;
    type: CanvasNodeType;
    title: string;
    label?: string;
    dataUrl?: string;
    url?: string;
    storageKey?: string;
    mimeType?: string;
    text?: string;
};

export type InsertAssetPayload =
    | { kind: "text"; content: string; title: string; assetId?: string; source?: "asset" | "library" }
    | { kind: "image"; dataUrl: string; title: string; storageKey?: string; assetId?: string; width?: number; height?: number; bytes?: number; mimeType?: string; source?: "asset" | "library" }
    | { kind: "video"; url: string; title: string; storageKey?: string; assetId?: string; width?: number; height?: number; bytes?: number; mimeType?: string; source?: "asset" | "library" }
    | { kind: "audio"; url: string; title: string; storageKey?: string; assetId?: string; bytes?: number; mimeType?: string; durationMs?: number; source?: "asset" | "library" };

export type PendingAgentAsset = {
    nodeId: string;
    payload: InsertAssetPayload;
    reference: CanvasAssistantReference;
};

export type CanvasPendingAgentRequest = {
    prompt: string;
    assets: PendingAgentAsset[];
    skills: CanvasAgentSkillSelection[];
};

export type CanvasAssistantImage = {
    id: string;
    dataUrl: string;
    storageKey?: string;
    prompt: string;
    source?: "asset" | "library";
};

export type CanvasAgentSkillSelection = {
    id: string;
    name: string;
    source: "system" | "user";
};

export const MAX_CANVAS_AGENT_SKILLS = 5;

export type CanvasAgentPhase =
    | "intake"
    | "concept"
    | "script"
    | "breakdown"
    | "references"
    | "storyboard"
    | "video"
    | "audio"
    | "review"
    | "complete";

export type CanvasAgentConfig = {
    mode?: "api" | "codex";
    codexModel?: string;
    codexEffort?: string;
    textApiMode: "chat" | "responses";
    textStreaming?: boolean;
    textReasoningEnabled?: boolean;
    autoGenerateMedia: boolean;
    imageQuality: string;
    imageSize: string;
    vquality: string;
    videoSize: string;
};

export type CanvasAgentState = {
    phase: CanvasAgentPhase;
    brief?: string;
    targetDurationSeconds?: number;
    approvedPlan?: string;
    approvedNodeIds: string[];
    referenceNodeIds: string[];
    pendingTaskIds: string[];
    completedTaskIds: string[];
};

export type CanvasAgentContent =
    | string
    | Array<
        | { type: "text"; text: string }
        | { type: "image_url"; image_url: { url: string } }
    >;

export type CanvasAgentToolCall = {
    id: string;
    name: string;
    arguments: Record<string, unknown>;
    argumentsError?: string;
};

export type CanvasAgentProtocolMessage =
    | { role: "user" | "system"; content: CanvasAgentContent; contextCompaction?: string }
    | { role: "assistant"; content?: string; reasoningContent?: string; responseItems?: unknown[]; toolCalls?: CanvasAgentToolCall[] }
    | { role: "tool"; content: string; toolCallId: string; name: string };

export type CanvasAssistantMessageStatus = "thinking" | "running" | "waiting" | "success" | "error";

export type CanvasAssistantQuestion = {
    question: string;
    options: string[];
};

export type CanvasAssistantMessage = {
    id: string;
    role: "user" | "assistant";
    text: string;
    questions?: CanvasAssistantQuestion[];
    status?: CanvasAssistantMessageStatus;
    activity?: string;
    reasoning?: string;
    references?: CanvasAssistantReference[];
    images?: CanvasAssistantImage[];
    skills?: CanvasAgentSkillSelection[];
    skillsSelected?: boolean;
};

export type CanvasAgentJsonFallbackMode = "structured-json" | "prompt-json";
export type CanvasAgentToolMode = "native" | CanvasAgentJsonFallbackMode;

export type CanvasAgentContextUsage = { tokens: number; contextWindow?: number | null; threadId?: string };

export type CanvasAssistantSession = {
    provider?: "api" | "codex";
    codexThreadId?: string;
    codexServiceId?: string;
    id: string;
    title: string;
    messages: CanvasAssistantMessage[];
    agentState: CanvasAgentState;
    protocolMessages: CanvasAgentProtocolMessage[];
    jsonToolFallbackKey?: string;
    jsonToolFallbackMode?: CanvasAgentJsonFallbackMode;
    activeSkills?: CanvasAgentSkillSelection[];
    contextCheckpoint?: string;
    contextUsage?: CanvasAgentContextUsage;
    createdAt: string;
    updatedAt: string;
};

export type ConnectionHandle = {
    nodeId: string;
    handleType: "source" | "target";
};

export type SelectionBox = {
    startWorldX: number;
    startWorldY: number;
    currentWorldX: number;
    currentWorldY: number;
    additive: boolean;
    initialSelectedNodeIds: string[];
};

export type ContextMenuState =
    | {
        type: "node";
        x: number;
        y: number;
        nodeId: string;
    }
    | {
        type: "connection";
        x: number;
        y: number;
        connectionId: string;
    };

export type CanvasSidePanelState = {
    open: boolean;
    width: number;
};

export type CanvasProject = {
    id: string;
    title: string;
    createdAt: string;
    updatedAt: string;
    /** 云端 revision；本地新建未入云前可缺省，首次 ops 成功后写入。 */
    revision?: number;
    /** 已核对的远端内容哈希；增量会话用它判断本地缓存是否干净。 */
    remoteContentHash?: string;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
    chatSessions: CanvasAssistantSession[];
    activeChatId: string | null;
    agentConfig: CanvasAgentConfig | null;
    autoTitlePending: boolean;
    pendingAgentRequest?: CanvasPendingAgentRequest;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    viewport: ViewportTransform;
    sidePanel: CanvasSidePanelState;
    agentPanel: CanvasSidePanelState;
};

export type CanvasProjectSaveStatus = "idle" | "pending" | "saving" | "uploading" | "saved" | "error";
