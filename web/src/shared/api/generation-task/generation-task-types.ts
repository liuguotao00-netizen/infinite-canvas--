/** 生成任务公共类型：任务、结果媒体、账单与客户端上下文。 */
export type CreateTaskBody = {
    type: "canvas_image" | "canvas_video" | "video" | "canvas_audio" | "canvas_text";
    operation?: string;
    prompt?: string;
    inputJson?: string;
    logicalModelId?: string;
    input?: Record<string, unknown>;
    source?: string;
    sourceId?: string;
    nodeId?: string;
    clientTaskId?: string;
    idempotencyKey?: string;
};

export type BackendGenerationMode = "image" | "video" | "audio";

export type BackendMediaRef = {
    id?: string;
    name?: string;
    type?: string;
    url?: string;
    storageKey?: string;
    dataUrl?: string;
    bytes?: number;
    width?: number;
    height?: number;
    durationMs?: number;
};

export type BackendVideoRefs = {
    references?: BackendMediaRef[];
    videoReferences?: BackendMediaRef[];
    audioReferences?: BackendMediaRef[];
    firstFrame?: BackendMediaRef | null;
    lastFrame?: BackendMediaRef | null;
};

type GenerationTaskStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled";
type GenerationTaskResultState = "NOT_AVAILABLE" | "PENDING_MATERIALIZATION" | "MATERIALIZING" | "READY" | "FAILED_RETRYABLE" | "FAILED_PERMANENT";

type GenerationTaskOutput = {
    outputIndex: number;
    mediaType: "image" | "video" | "audio" | string;
    providerArtifactRef?: string;
    materializedAssetId?: string;
};

export type GenerationMediaRef = {
    mediaType?: string;
    dataUrl?: string;
    storageKey?: string;
    width?: number;
    height?: number;
    durationMs?: number;
    bytes?: number;
    mimeType?: string;
};

export type BackendGenerationResult = {
    mode?: "image" | "video" | "audio" | "text" | string;
    media?: GenerationMediaRef[];
    text?: string;
};

type GenerationTaskBilling = {
    amountMicrocredits: number;
    reservedMicrocredits: number;
    chargedMicrocredits?: number;
    refundedMicrocredits: number;
    status: "reserved" | "running" | "settled" | "refunded" | "uncertain" | string;
};

type GenerationTaskClientContext = {
    nodeId?: string;
    batchId?: string;
    batchIndex?: number;
    batchCount?: number;
    conversationId?: string;
    messageId?: string;
    assetTitle?: string;
};

type GenerationTaskTaskFacts = {
    code?: string;
    submissionOutcome?: string;
    retryClass?: string;
    diagnosticId?: string;
    safeMessage?: string;
    taskSubmitted?: boolean;
    canRetry?: boolean;
};

/** 与 TaskSummary 对齐。媒体只在 resultJson.media[]；outputs 为指针。 */
export type GenerationTask = {
    id: string;
    projectId?: string;
    type?: string;
    status: GenerationTaskStatus | string;
    stage?: string;
    mediaStage?: string;
    canRecoverMedia?: boolean;
    progress?: number;
    prompt?: string;
    inputJson?: string;
    operation?: string;
    provider?: string;
    model?: string;
    providerRequestId?: string;
    providerCancelStatus?: string;
    providerCancelError?: string;
    providerCancelAttempts?: number;
    providerCancelRequestedAt?: string;
    providerCancelledAt?: string;
    error?: string;
    source?: string;
    sourceId?: string;
    text?: string;
    resultJson?: string;
    resultState?: GenerationTaskResultState;
    outputs?: GenerationTaskOutput[];
    attempts?: number;
    startedAt?: string;
    completedAt?: string;
    createdAt?: string;
    updatedAt?: string;
    billing?: GenerationTaskBilling;
    clientContext?: GenerationTaskClientContext;
    taskFacts?: GenerationTaskTaskFacts;
};

export type CreateTaskResult = {
    type: string;
    task: GenerationTask;
};

