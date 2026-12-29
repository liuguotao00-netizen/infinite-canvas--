export const CANVAS_AGENT_ACTION_NAMES = [
    "present_choices",
    "get_canvas_summary",
    "get_selected_nodes",
    "query_canvas_nodes",
    "get_node",
    "get_upstream_nodes",
    "get_downstream_nodes",
    "get_connected_nodes",
    "get_generation_config",
    "list_models",
    "preflight_media",
    "get_generation_task",
    "skill_search",
    "read_skill_file",
    "set_agent_state",
    "create_primary_script_node",
    "create_text_node",
    "update_text_node",
    "update_node",
    "delete_node",
    "create_connection",
    "delete_connection",
    "create_group",
    "arrange_nodes",
    "apply_canvas_batch",
    "generate_image",
    "edit_image",
    "generate_video",
    "generate_audio",
    "generate_media_batch",
    "media_batch_control",
    "get_media_task_status",
    "analyze_video",
] as const;

export type CanvasAgentActionName = (typeof CANVAS_AGENT_ACTION_NAMES)[number];

export type CanvasAgentAction = {
    id: string;
    name: CanvasAgentActionName;
    arguments: Record<string, unknown>;
};

/** 工具错误分类：只对真实失败使用，等待/未执行/待核对应由 pending/deferred 状态表达。 */
export type CanvasAgentErrorClass =
    | "invalid_arguments"
    | "state_conflict"
    | "permission_violation"
    | "upstream_failure"
    | "admission_failure"
    | "context_budget_exceeded"
    | "timeout"
    | "cancelled"
    | "internal"
    | "unknown";

/** 统一错误纠正动作；resend 仅用于 approval_deferred（前置审批暂停导致同批调用未执行）。 */
export type CanvasAgentRequiredAction =
    | "fix_arguments"
    | "reread_canvas"
    | "retry"
    | "ask_user"
    | "report_to_user"
    | "resend"
    | "review";

/** tool_completed 的确定业务结果，禁止用通用成功代替草稿/提交/物化事实。 */
export const CANVAS_AGENT_TOOL_OUTCOMES = [
    "completed",
    "executed",
    "draft_created",
    "submitted",
    "materialized",
    "answered",
] as const;
export type CanvasAgentToolOutcome = (typeof CANVAS_AGENT_TOOL_OUTCOMES)[number];

/** Agent Run 权威运行态枚举（含等待异步媒体生成/批量媒体完成的 waiting_media）。 */
export const AGENT_RUN_STATUSES = [
    "queued",
    "running",
    "waiting_input",
    "waiting_approval",
    "waiting_media",
    "completed",
    "failed",
    "cancelled",
] as const;

/** tool_pending 非终态：等待审批、等待表单输入、等待媒体生成或结果待核对（含失租中断）。 */
export const CANVAS_AGENT_TOOL_PENDING_CODES = [
    "waiting_approval",
    "waiting_input",
    "waiting_media",
    "needs_review",
    "interrupted",
] as const;
export type CanvasAgentToolPendingCode = (typeof CANVAS_AGENT_TOOL_PENDING_CODES)[number];

/** 批量媒体生成模式（对齐后端 MediaBatchProgressPayload.Mode）。 */
export type CanvasAgentMediaBatchMode = "image" | "video" | "audio";

/** 批量媒体生成整体阶段（对齐后端 dto.MediaBatchPhase* 权威常量）。 */
export type CanvasAgentMediaBatchPhase =
    | "approval"
    | "canary"
    | "canary_done"
    | "running"
    | "done";

/** 批量媒体生成单项状态（对齐后端 dto.MediaBatchItem* 权威常量）。 */
export type CanvasAgentMediaBatchItemStatus =
    | "pending"
    | "submitted"
    | "succeeded"
    | "failed"
    | "cancelled";

/** 批量媒体生成单条任务进度项（对齐后端 dto.MediaBatchItemProgress）。 */
export type CanvasAgentMediaBatchItem = {
    index: number;
    nodeId: string;
    title?: string;
    status: CanvasAgentMediaBatchItemStatus;
    error?: string;
    attempts?: number;
};

/** 批量媒体生成进度快照（对齐后端 dto.MediaBatchProgressPayload，支持全量与按 index 增量 delta 合并）。 */
export type CanvasAgentMediaBatchProgress = {
    batchId: string;
    mode: CanvasAgentMediaBatchMode;
    phase: CanvasAgentMediaBatchPhase;
    concurrency: number;
    total: number;
    delta?: boolean;
    items: CanvasAgentMediaBatchItem[];
};

/** tool_deferred 终态：确定未执行，不标红、不计真实失败。 */
export const CANVAS_AGENT_TOOL_DEFERRED_CODES = [
    "approval_deferred",
    "approval_rejected",
    "approval_expired",
    "approval_invalidated",
    "superseded_by_node",
    "timeout",
    "cancelled",
] as const;
export type CanvasAgentToolDeferredCode = (typeof CANVAS_AGENT_TOOL_DEFERRED_CODES)[number];

/** 工具参数自动纠偏状态枚举（与后端 dto.ToolCorrection* 严格双向对账）。 */
export const CANVAS_AGENT_TOOL_CORRECTION_STATUSES = [
    "correcting",
    "exhausted",
    "recovered",
] as const;
export type CanvasAgentToolCorrectionStatus = (typeof CANVAS_AGENT_TOOL_CORRECTION_STATUSES)[number];

type CanvasAgentToolDeliveryDraft = {
    nodeId?: string;
    revision?: number;
    submitted: boolean;
};

type CanvasAgentToolDeliverySubmission = {
    submitted: boolean;
    taskId?: string;
    known?: boolean;
};

type CanvasAgentToolDeliveryGeneration = {
    /** 真实任务状态原值（Go 侧可能为 running/loading/success/error 等），展示层映射未知值为待核对。 */
    status: string;
    taskId?: string;
};

type CanvasAgentToolDeliveryMaterialization = {
    expected: number;
    materialized: number;
    failedOutputIndexes?: number[];
};

type CanvasAgentToolDeliveryWriteback = {
    state: "pending" | "committed" | "failed";
    nodeId?: string;
    taskId?: string;
};

type CanvasAgentToolDeliveryBilling = {
    state: "none" | "reserved" | "settled" | "refunded" | "pending_review";
};

/** 六类交付事实中与工具卡直接相关的真实回执子集；缺失字段不推测、不伪造。 */
export type CanvasAgentToolDeliveryFacts = {
    draft?: CanvasAgentToolDeliveryDraft;
    submission?: CanvasAgentToolDeliverySubmission;
    generation?: CanvasAgentToolDeliveryGeneration;
    materialization?: CanvasAgentToolDeliveryMaterialization;
    writeback?: CanvasAgentToolDeliveryWriteback;
    billing?: CanvasAgentToolDeliveryBilling;
};

export const CANVAS_AGENT_WAITING_CALL_STATUSES = [
    "waiting",
    "ready",
    "resuming",
    "resumed",
    "expired",
    "cancelled",
] as const;
export type CanvasAgentWaitingCallStatus = (typeof CANVAS_AGENT_WAITING_CALL_STATUSES)[number];

export const CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION = 2;

const CANVAS_AGENT_PROTOCOL_ISSUE_CODES = [
    "unknown_event",
    "invalid_event",
    "unknown_field",
    "sequence_gap",
    "terminal_conflict",
    "invalid_snapshot",
    "projection_version_mismatch",
] as const;
export type CanvasAgentProtocolIssueCode = (typeof CANVAS_AGENT_PROTOCOL_ISSUE_CODES)[number];

/** 未知/损坏/旧协议事件显式进入待核对，不猜测归约。 */
export type CanvasAgentProtocolIssue = {
    code: CanvasAgentProtocolIssueCode;
    message: string;
    sequence?: number;
    kind?: string;
    toolCallId?: string;
    toolName?: string;
};

type CanvasAgentValidationIssue = {
    field?: string;
    issue: string;
    expected?: string;
    guidance?: string;
};

export type CanvasAgentToolResult = {
    ok: boolean;
    code?: string;
    message?: string;
    errorClass?: CanvasAgentErrorClass;
    errorClassLabel?: string;
    retryable?: boolean;
    requiredAction?: CanvasAgentRequiredAction;
    field?: string;
    issue?: string;
    expected?: string;
    guidance?: string;
    exampleArguments?: Record<string, unknown>;
    issues?: CanvasAgentValidationIssue[];
    correctionStatus?: CanvasAgentToolCorrectionStatus;
    pending?: boolean;
    pendingCode?: CanvasAgentToolPendingCode;
    deferred?: boolean;
    deferredCode?: CanvasAgentToolDeferredCode;
    outcome?: string;
    waitingCallId?: string;
    approvalId?: string;
    intentId?: string;
    userTaskId?: string;
    taskId?: string;
    nodeId?: string;
    groupId?: string;
    attempt?: number;
    maxAttempts?: number;
    parameters?: Record<string, unknown>;
    state?: Record<string, unknown>;
    workVersion?: number;
    reason?: string;
    taskSubmitted?: boolean;
    taskFacts?: Record<string, unknown>;
    [key: string]: unknown;
};

export type CanvasAgentToolDefinition = {
    type: "function";
    function: {
        name: CanvasAgentActionName;
        description: string;
        parameters: {
            type: "object";
            properties: Record<string, unknown>;
            required?: string[];
            additionalProperties: false;
        };
    };
};
