import type {
    CanvasAgentErrorClass,
    CanvasAgentMediaBatchProgress,
    CanvasAgentProtocolIssue,
    CanvasAgentProtocolIssueCode,
    CanvasAgentRequiredAction,
    CanvasAgentToolCorrectionStatus,
    CanvasAgentToolDeferredCode,
    CanvasAgentToolDeliveryFacts,
    CanvasAgentToolOutcome,
    CanvasAgentToolPendingCode,
    CanvasAgentWaitingCallStatus,
} from "./canvas-agent";
import type { ApiCanvasAgentContextUsageState, CanvasAgentContextUsage } from "./canvas-context-usage";
import type { CanvasNodeType, InsertAssetPayload } from "./canvas-node";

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

export type PendingAgentAsset = {
    nodeId: string;
    payload: InsertAssetPayload;
    reference: CanvasAssistantReference;
};

export type CanvasPendingAgentRequest = {
    prompt: string;
    assets: PendingAgentAsset[];
    pinnedSkillIds: string[];
};

export type CanvasAssistantImage = {
    id: string;
    dataUrl: string;
    storageKey?: string;
    prompt: string;
    source?: "asset" | "library";
};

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
    textModel?: string;
    textChannelId?: string;
    maxCredits?: number;
    maxSteps?: number;
    maxGenerationTasks?: number;
    maxVideoSeconds?: number;
    textThinkingLevel?: string;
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

export type CanvasAssistantMessageStatus = "thinking" | "running" | "waiting" | "success" | "error";

export type CanvasAgentMemoryUpdate = {
    revisionId: string;
    status: "applied" | "pending_review" | "unchanged" | string;
    summary?: string;
    changes?: Array<{ kind: string; id: string; section: string; before?: string; after?: string }>;
    charCount?: number;
    capacity?: number;
    revision?: number;
    undone?: boolean;
};

/** 一次显式发送的最小非敏感快照；重试用它重建原请求，不保存 Base64、凭据、租约、授权或审批记录。 */
export type CanvasAgentRetryMediaSelection = {
    logicalModelId?: string;
    channelId?: string;
    modelKey?: string;
    size?: string;
    quality?: string;
    vquality?: string;
    seconds?: number;
    generateAudio?: boolean;
    voice?: string;
    instructions?: string;
    audioFormat?: string;
    audioSpeed?: string;
};

type CanvasAgentRetryReference = {
    id: string;
    type: string;
    title?: string;
    label?: string;
};

export type CanvasAgentRetryContext = {
    /** 原提交文本（仅含用户主动输入的文字及句中主动点名的 @[skill:id]）。 */
    prompt: string;
    references: CanvasAgentRetryReference[];
    selectedNodeIds: string[];
    pinnedSkillIds: string[];
    textModel: string;
    textChannelId: string;
    textThinkingLevel?: string;
    logicalModelId?: string;
    channelId?: string;
    modelKey?: string;
    media: {
        image: CanvasAgentRetryMediaSelection;
        video: CanvasAgentRetryMediaSelection;
        audio: CanvasAgentRetryMediaSelection;
    };
    maxCredits?: number;
    maxSteps?: number;
    maxGenerationTasks?: number;
    maxVideoSeconds?: number;
    enableVideoAnalysis?: boolean;
};

/** 活动时间线片段：只记录思考与工具调用的真实时序，正文仍汇总在 text 中展示。 */
export type CanvasAssistantActivitySegment =
    | { kind: "reasoning"; id: string; text: string }
    | { kind: "tool"; id: string; callId: string };

export type CanvasAssistantMessage = {
    id: string;
    role: "user" | "assistant";
    text: string;
    /** 仅持久化已提交的权威正文（与临时流式缓冲物理隔离，刷新恢复零双拼）。 */
    committedText?: string;
    /** 按服务端 messageId 幂等归约的已提交正文段列表。 */
    committedSegments?: Array<{ id: string; text: string }>;
    /** 当前消息关联的批量媒体生成实时进度快照。 */
    mediaBatch?: CanvasAgentMediaBatchProgress;
    /** 仅成功助手终态可携带；展示文本就是下一条普通用户消息。 */
    suggestions?: string[];
    status?: CanvasAssistantMessageStatus;
    /** 失败态显式持久化错误文案，防止落盘投影收敛 text 为 committedText 后刷新空白。 */
    error?: string;
    activity?: string;
    /** 与连续游标一并保存，刷新后 message_end 不重复追加已经消费的增量。 */
    streamProgress?: Record<string, { text?: boolean; reasoning?: boolean }>;
    /** 过程时间线：按事件顺序保存思考段与工具调用位置，避免统一投影时把思考/工具重排。 */
    activityTimeline?: CanvasAssistantActivitySegment[];
    /** API Run 与该助手/用户消息的稳定关联；刷新恢复不依赖“最后一条助手消息”。 */
    runId?: string;
    /** Run 事件流投影的当前等待指针，用于核对待审批归属。 */
    waitingCall?: CanvasAgentWaitingCall;
    references?: CanvasAssistantReference[];
    images?: CanvasAssistantImage[];
    toolEvents?: CanvasAgentToolEvent[];
    memoryUpdates?: CanvasAgentMemoryUpdate[];
    protocolIssues?: CanvasAgentProtocolIssue[];
    diagnosticId?: string;
};

type CanvasAgentToolEventStatus = "running" | "pending" | "completed" | "deferred" | "failed";

type CanvasAgentDeferredCompletedAction = {
    callId: string;
    name: string;
    outcome?: string;
    summary?: string;
};

/** 单步画布变更的 CAS 撤销回执：仅由服务端对可撤销的画布写操作签发。 */
export type CanvasUndoReceipt = {
    runId: string;
    canvasId: string;
    stepId: string;
    expectedSnapshotHash: string;
};

/** 归约阶段从真实工具结果生成的安全可读回执；只保留展示事实，不保存原始 result。 */
export type CanvasAgentToolReceipt = {
    facts: string[];
};

/** 工具卡投影：状态与等待/终态分离，只由终态工具事件或真实回执更新。 */
export type CanvasAgentToolEvent = {
    id: string;
    groupId?: string;
    name: string;
    status: CanvasAgentToolEventStatus;
    summary?: string;
    arguments?: Record<string, unknown>;
    receipt?: CanvasAgentToolReceipt;
    code?: string;
    nodeId?: string;
    nodeIds?: string[];
    diagnosticId?: string;
    outcome?: CanvasAgentToolOutcome;
    pendingCode?: CanvasAgentToolPendingCode;
    deferredCode?: CanvasAgentToolDeferredCode;
    errorClass?: CanvasAgentErrorClass;
    errorClassLabel?: string;
    retryable?: boolean;
    requiredAction?: CanvasAgentRequiredAction;
    reason?: string;
    taskSubmitted?: boolean;
    correctionStatus?: CanvasAgentToolCorrectionStatus;
    field?: string;
    issue?: string;
    expected?: string;
    guidance?: string;
    exampleArguments?: Record<string, unknown>;
    taskId?: string;
    approvalId?: string;
    waitingCallId?: string;
    formId?: string;
    formVersion?: number;
    revision?: number;
    mutationId?: string;
    delivery?: CanvasAgentToolDeliveryFacts;
    userTaskId?: string;
    completedActions?: CanvasAgentDeferredCompletedAction[];
    attempt?: number;
    maxAttempts?: number;
    protocolIssue?: CanvasAgentProtocolIssueCode;
    undo?: CanvasUndoReceipt;
    undoStatus?: "applied" | "undone";
};

/** 审批/表单/媒体等待独立状态，不写入工具终态卡。 */
export type CanvasAgentWaitingCall = {
    waitingCallId: string;
    runtime: string;
    kind?: "approval" | "form" | "media" | "media_batch" | string;
    callId: string;
    tool?: string;
    formId: string;
    formVersion: number;
    taskId?: string;
    batchId?: string;
    status: CanvasAgentWaitingCallStatus;
};

type CanvasAssistantSessionBase = {
    id: string;
    title: string;
    messages: CanvasAssistantMessage[];
    /** 当前会话固定的技能 ID 列表（仅作用于会话维度，不拼接进消息正文）。 */
    pinnedSkillIds?: string[];
    createdAt: string;
    updatedAt: string;
};

/** API 模式会话：服务端 Run + 事件流为权威，前端仅保存 UI 投影与恢复游标。 */
export type ApiCanvasAssistantSession = CanvasAssistantSessionBase & {
    provider: "api";
    /** 硬切后的 API 会话 UI schema v3（committedSegments + mediaBatch）；旧浏览器会话不兼容并直接丢弃。 */
    uiSchema: 3;
    runId?: string;
    lastEventSeq?: number;
    thinkingLevel?: string;
    contextUsage?: ApiCanvasAgentContextUsageState;
    /** 按助手消息 ID 保存的最小重试快照，随账号隔离的画布会话存储持久化。 */
    retryContexts?: Record<string, CanvasAgentRetryContext>;
};

/** Codex 本地模式会话：保留 Codex 线程与本地动作状态，不与 API Run 字段混用。 */
export type CodexCanvasAssistantSession = CanvasAssistantSessionBase & {
    provider: "codex";
    codexThreadId?: string;
    codexServiceId?: string;
    codexModel?: string;
    codexEffort?: string;
    agentState?: CanvasAgentState;
    contextUsage?: CanvasAgentContextUsage;
};

export type CanvasAssistantSession = ApiCanvasAssistantSession | CodexCanvasAssistantSession;
