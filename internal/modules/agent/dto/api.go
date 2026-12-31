package dto

import (
	"encoding/json"
	"time"
)

// 事件类型常量；agent_run_events.kind 与 SSE event 载荷均使用这些稳定值。
const (
	EventRunStatus          = "run_status"
	EventMessageStart       = "message_start"
	EventMessageDelta       = "message_delta"
	EventMessageEnd         = "message_end"
	EventReasoningDelta     = "reasoning_delta"
	EventToolStarted        = "tool_started"
	EventToolPending        = "tool_pending"
	EventToolCompleted      = "tool_completed"
	EventToolFailed         = "tool_failed"
	EventToolDeferred       = "tool_deferred"
	EventTaskFacts          = "task_facts"
	EventContextUsage       = "context_usage"
	EventThinkingAdjusted   = "thinking_adjusted"
	EventModelRetry         = "model_retry"
	EventRouteChanged       = "route_changed"
	EventCanvasChanged      = "canvas_changed"
	EventCanvasUndone       = "canvas_undone"
	EventCompaction         = "compaction"
	EventWaitingCall        = "waiting_call"
	EventMediaBatchProgress = "media_batch_progress"
	EventRunCompleted       = "run_completed"
	EventRunFailed          = "run_failed"
	EventRunCancelled       = "run_cancelled"
)

// RunSnapshot 是 Run 的公开快照。
type RunSnapshot struct {
	ID                 string         `json:"id"`
	ProjectID          string         `json:"projectId"`
	ConversationID     string         `json:"conversationId"`
	Status             string         `json:"status"`
	Revision           int64          `json:"revision"`
	LatestEventSeq     int64          `json:"latestEventSeq"`
	ModelSelection     ModelSelection `json:"modelSelection"`
	ThinkingLevel      string         `json:"thinkingLevel,omitempty"`
	AgentTurnID        string         `json:"agentTurnId,omitempty"`
	MaxCredits         float64        `json:"maxCredits,omitempty"`
	MaxSteps           int            `json:"maxSteps,omitempty"`
	MaxGenerationTasks int            `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds    int            `json:"maxVideoSeconds,omitempty"`
	BudgetExpiresAt    *time.Time     `json:"budgetExpiresAt,omitempty"`
	ActiveTaskID       string         `json:"activeTaskId,omitempty"`
	ErrorCode          string         `json:"errorCode,omitempty"`
	Error              string         `json:"error,omitempty"`
	CreatedAt          time.Time      `json:"createdAt"`
	UpdatedAt          time.Time      `json:"updatedAt"`
	CompletedAt        *time.Time     `json:"completedAt,omitempty"`
	Suggestions        []string       `json:"suggestions,omitempty"`
	FinalText          string         `json:"finalText,omitempty"`
	// Projection 是与 latestEventSeq 同版本的终态工具投影；前端按 version+eventWatermark 严格校验。
	Projection *RunSnapshotProjection `json:"projection,omitempty"`
}

// SnapshotProjectionVersion 是 RunSnapshot.Projection 的终态契约版本，与前端共享；v2 要求携带 contextUsage 列表。
const SnapshotProjectionVersion = 2

// RunSnapshotProjection 由持久化工具调用、等待指针与各范围最近一次用量确定性投影，水位必须等于 latestEventSeq。
type RunSnapshotProjection struct {
	Version        int                         `json:"version"`
	EventWatermark int64                       `json:"eventWatermark"`
	Tools          []RunToolProjection         `json:"tools"`
	WaitingCall    *WaitingCallPayload         `json:"waitingCall"`
	ContextUsage   []RunContextUsageProjection `json:"contextUsage"`
	MediaBatch     *MediaBatchProgressPayload  `json:"mediaBatch,omitempty"`
}

// RunContextUsageProjection 是单个范围在水位内最近一次用量记录（包含 invalidated），每范围至多一项。
type RunContextUsageProjection struct {
	Sequence int64               `json:"sequence"`
	Payload  ContextUsagePayload `json:"payload"`
}

// RunToolProjection 复用对应终态事件载荷形状（tool_pending/tool_completed/tool_failed/tool_deferred）。
type RunToolProjection struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

// KnowledgeRunConfig 是启动 Run 时的知识库检索边界配置（Presets 为空代表智能自动；支持多场景并集挂载），不侵入对话正文。
type KnowledgeRunConfig struct {
	AutoSystem         *bool    `json:"autoSystem,omitempty"`
	Presets            []string `json:"presets,omitempty"`
	PinnedSourceIDs    []string `json:"pinnedSourceIds,omitempty"`
	MentionedSourceIDs []string `json:"mentionedSourceIds,omitempty"`
}

// CreateRunRequest 是 POST /api/v1/agent/runs 的请求体。
type CreateRunRequest struct {
	ConversationID      string              `json:"conversationId"`
	ProjectID           string              `json:"projectId"`
	Prompt              string              `json:"prompt"`
	References          []Reference         `json:"references,omitempty"`
	SelectedNodeIDs     []string            `json:"selectedNodeIds,omitempty"`
	PinnedSkillIDs      []string            `json:"pinnedSkillIds,omitempty"`
	Knowledge           *KnowledgeRunConfig `json:"knowledge,omitempty"`
	ModelSelection      ModelSelection      `json:"modelSelection,omitempty"`
	TextModel           string              `json:"textModel,omitempty"`
	TextChannelID       string              `json:"textChannelId,omitempty"`
	TextThinkingLevel   string              `json:"textThinkingLevel,omitempty"`
	LogicalModelID      string              `json:"logicalModelId,omitempty"`
	MaxCredits          float64             `json:"maxCredits,omitempty"`
	MaxSteps            int                 `json:"maxSteps,omitempty"`
	MaxGenerationTasks  int                 `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds     int                 `json:"maxVideoSeconds,omitempty"`
	ExpectedRevision    int64               `json:"expectedRevision,omitempty"`
	IdempotencyKey      string              `json:"idempotencyKey,omitempty"`
	EnableVideoAnalysis bool                `json:"enableVideoAnalysis,omitempty"`
}

type Reference struct {
	ID    string `json:"id,omitempty"`
	Type  string `json:"type,omitempty"`
	Title string `json:"title,omitempty"`
	Label string `json:"label,omitempty"`
}

// MediaPreference 是启动 Run 时的有效媒体配置快照，仅允许传入公开模型标识和生成偏好。
type MediaPreference struct {
	LogicalModelID  string `json:"logicalModelId,omitempty"`
	ChannelID       string `json:"channelId,omitempty"`
	ModelKey        string `json:"modelKey,omitempty"`
	Size            string `json:"size,omitempty"`
	Quality         string `json:"quality,omitempty"`
	Vquality        string `json:"vquality,omitempty"`
	Seconds         int    `json:"seconds,omitempty"`
	GenerateAudio   *bool  `json:"generateAudio,omitempty"`
	PromptExtend    *bool  `json:"promptExtend,omitempty"`
	OutputFormat    string `json:"outputFormat,omitempty"`
	CameraFixed     *bool  `json:"cameraFixed,omitempty"`
	ReturnLastFrame *bool  `json:"returnLastFrame,omitempty"`
	Voice           string `json:"voice,omitempty"`
	Instructions    string `json:"instructions,omitempty"`
	AudioFormat     string `json:"audioFormat,omitempty"`
	AudioSpeed      string `json:"audioSpeed,omitempty"`
}
type ModelSelection struct {
	Media          map[string]MediaPreference `json:"media,omitempty"`
	LogicalModelID string                     `json:"logicalModelId,omitempty"`
	ChannelID      string                     `json:"channelId,omitempty"`
	ModelKey       string                     `json:"modelKey,omitempty"`
	TextModel      string                     `json:"textModel,omitempty"`
	TextChannelID  string                     `json:"textChannelId,omitempty"`
}

// CreateRunResponse 返回初始快照与初始事件游标。
type CreateRunResponse struct {
	Run    RunSnapshot `json:"run"`
	Cursor int64       `json:"cursor"`
}

// RunEvent 是事件日志与 SSE 的线协议 DTO。
type RunEvent struct {
	RunID     string          `json:"runId"`
	Sequence  int64           `json:"sequence"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

type RunStatusPayload struct {
	Status    string `json:"status"`
	Revision  int64  `json:"revision"`
	ErrorCode string `json:"errorCode,omitempty"`
	Error     string `json:"error,omitempty"`
}

type MessageStartPayload struct {
	MessageID string `json:"messageId"`
	Role      string `json:"role"`
}

type MessageDeltaPayload struct {
	MessageID string `json:"messageId"`
	Delta     string `json:"delta"`
}

type MessageEndPayload struct {
	MessageID string `json:"messageId"`
	Text      string `json:"text,omitempty"`
	Reasoning string `json:"reasoning,omitempty"`
}

// EphemeralDelta 是纯内存/PubSub 直推的临时流式增量（SSE event: agent_delta），
// 不落 PG 事件表、不推进 seq 游标；慢消费丢帧由权威 message_end 检查点兜底对齐。
type EphemeralDelta struct {
	RunID     string `json:"runId"`
	MessageID string `json:"messageId"`
	Kind      string `json:"kind"` // "text" | "reasoning"
	Delta     string `json:"delta"`
}

type ToolStartedPayload struct {
	CallID      string          `json:"callId"`
	Name        string          `json:"name"`
	Arguments   json.RawMessage `json:"arguments,omitempty"`
	GroupID     string          `json:"groupId,omitempty"`
	Attempt     int             `json:"attempt,omitempty"`
	MaxAttempts int             `json:"maxAttempts,omitempty"`
	Summary     string          `json:"summary,omitempty"`
}

// ToolPendingPayload 表示工具进入非终态等待或待核对：等待审批/表单、失租或结果待核对。
type ToolPendingPayload struct {
	CallID        string `json:"callId"`
	Name          string `json:"name"`
	Code          string `json:"code"`
	Summary       string `json:"summary,omitempty"`
	WaitingCallID string `json:"waitingCallId,omitempty"`
	ApprovalID    string `json:"approvalId,omitempty"`
	IntentID      string `json:"intentId,omitempty"`
	FormID        string `json:"formId,omitempty"`
	FormVersion   int64  `json:"formVersion,omitempty"`
	TaskID        string `json:"taskId,omitempty"`
	BatchID       string `json:"batchId,omitempty"`
	Kind          string `json:"kind,omitempty"`
	GroupID       string `json:"groupId,omitempty"`
	Attempt       int    `json:"attempt,omitempty"`
	MaxAttempts   int    `json:"maxAttempts,omitempty"`
	DiagnosticID  string `json:"diagnosticId,omitempty"`
}

type ToolCompletedPayload struct {
	CallID           string             `json:"callId"`
	Name             string             `json:"name"`
	Outcome          string             `json:"outcome"`
	Result           map[string]any     `json:"result"`
	Summary          string             `json:"summary,omitempty"`
	Code             string             `json:"code,omitempty"`
	NodeID           string             `json:"nodeId,omitempty"`
	NodeIDs          []string           `json:"nodeIds,omitempty"`
	TaskID           string             `json:"taskId,omitempty"`
	ApprovalID       string             `json:"approvalId,omitempty"`
	WaitingCallID    string             `json:"waitingCallId,omitempty"`
	DiagnosticID     string             `json:"diagnosticId,omitempty"`
	TaskFacts        map[string]any     `json:"taskFacts,omitempty"`
	Billing          map[string]any     `json:"billing,omitempty"`
	Revision         int64              `json:"revision,omitempty"`
	MutationID       string             `json:"mutationId,omitempty"`
	GroupID          string             `json:"groupId,omitempty"`
	Attempt          int                `json:"attempt,omitempty"`
	MaxAttempts      int                `json:"maxAttempts,omitempty"`
	CorrectionStatus string             `json:"correctionStatus,omitempty"`
	DeliveryFacts    map[string]any     `json:"delivery,omitempty"`
	Undo             *CanvasUndoReceipt `json:"undo,omitempty"`
	UndoStatus       string             `json:"undoStatus,omitempty"`
}

// ToolFailedPayload 只在确定失败时产生；等待、未执行与结果待核对不使用该事件。
type ToolFailedPayload struct {
	CallID           string         `json:"callId"`
	Name             string         `json:"name"`
	Code             string         `json:"code"`
	Message          string         `json:"message,omitempty"`
	ErrorClass       string         `json:"errorClass"`
	ErrorClassLabel  string         `json:"errorClassLabel"`
	Retryable        bool           `json:"retryable"`
	RequiredAction   string         `json:"requiredAction"`
	Reason           string         `json:"reason,omitempty"`
	TaskSubmitted    *bool          `json:"taskSubmitted,omitempty"`
	Field            string         `json:"field,omitempty"`
	Issue            string         `json:"issue,omitempty"`
	Expected         string         `json:"expected,omitempty"`
	Guidance         string         `json:"guidance,omitempty"`
	ExampleArguments map[string]any `json:"exampleArguments,omitempty"`
	DiagnosticID     string         `json:"diagnosticId,omitempty"`
	GroupID          string         `json:"groupId,omitempty"`
	Attempt          int            `json:"attempt,omitempty"`
	MaxAttempts      int            `json:"maxAttempts,omitempty"`
	CorrectionStatus string         `json:"correctionStatus,omitempty"`
	Result           map[string]any `json:"result,omitempty"`
}

// DeferredCompletedAction 描述同一批次中在审批/表单暂停前已经产生真实结果的调用。
type DeferredCompletedAction struct {
	CallID  string `json:"callId"`
	Name    string `json:"name"`
	Outcome string `json:"outcome,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// ToolDeferredPayload 表示确定未执行的终态（拒绝/过期/失效/让位/取消/安全超时），不标红。
type ToolDeferredPayload struct {
	CallID           string                    `json:"callId"`
	Name             string                    `json:"name"`
	Code             string                    `json:"code"`
	Reason           string                    `json:"reason,omitempty"`
	Message          string                    `json:"message,omitempty"`
	RequiredAction   string                    `json:"requiredAction,omitempty"`
	WaitingCallID    string                    `json:"waitingCallId,omitempty"`
	ApprovalID       string                    `json:"approvalId,omitempty"`
	IntentID         string                    `json:"intentId,omitempty"`
	UserTaskID       string                    `json:"userTaskId,omitempty"`
	CompletedActions []DeferredCompletedAction `json:"completedActions,omitempty"`
	GroupID          string                    `json:"groupId,omitempty"`
	Attempt          int                       `json:"attempt,omitempty"`
	MaxAttempts      int                       `json:"maxAttempts,omitempty"`
	Result           map[string]any            `json:"result,omitempty"`
}

type ToolValidationIssue struct {
	Field    string `json:"field,omitempty"`
	Issue    string `json:"issue"`
	Expected string `json:"expected,omitempty"`
	Guidance string `json:"guidance,omitempty"`
}

// WaitingCallPayload 是等待表单调用状态的界面投影；不包含表单答案正文。
type WaitingCallPayload struct {
	WaitingCallID string `json:"waitingCallId"`
	Runtime       string `json:"runtime"`
	Kind          string `json:"kind,omitempty"`
	CallID        string `json:"callId"`
	Tool          string `json:"tool,omitempty"`
	FormID        string `json:"formId"`
	FormVersion   int64  `json:"formVersion"`
	TaskID        string `json:"taskId,omitempty"`
	BatchID       string `json:"batchId,omitempty"`
	Status        string `json:"status"`
}

// MediaBatchItemProgress 是单条批量媒体项的进度投影，用于全量/增量 SSE 与进度条渲染。
type MediaBatchItemProgress struct {
	Index    int    `json:"index"`
	NodeID   string `json:"nodeId"`
	Title    string `json:"title,omitempty"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
}

// MediaBatchProgressPayload 是 media_batch_progress 事件及快照投影的统一载荷。
// 阶段切换时发送全量条目（Delta=false），单条状态变化时仅发送变化项（Delta=true）。
type MediaBatchProgressPayload struct {
	BatchID     string                   `json:"batchId"`
	Mode        string                   `json:"mode"`
	Phase       string                   `json:"phase"`
	Concurrency int                      `json:"concurrency"`
	Total       int                      `json:"total"`
	Delta       bool                     `json:"delta,omitempty"`
	Items       []MediaBatchItemProgress `json:"items"`
}

// ContextUsagePayload 公共必填字段只有 schemaVersion/scope/state；其余字段按范围与状态互斥使用。
// 指针数字用于区分字段缺失与真实零值，输出时通过 omitempty 保证禁止字段不出现。
type ContextUsagePayload struct {
	SchemaVersion   int                     `json:"schemaVersion"`
	Scope           string                  `json:"scope"`
	State           string                  `json:"state"`
	Source          string                  `json:"source,omitempty"`
	Step            int                     `json:"step,omitempty"`
	Attempt         int                     `json:"attempt,omitempty"`
	Tokens          *int64                  `json:"tokens,omitempty"`
	ContextWindow   *int64                  `json:"contextWindow,omitempty"`
	MaxOutputTokens *int64                  `json:"maxOutputTokens,omitempty"`
	InputBudget     *int64                  `json:"inputBudget,omitempty"`
	Breakdown       []ContextBreakdownEntry `json:"breakdown,omitempty"`
	Reason          string                  `json:"reason,omitempty"`
}

// ContextBreakdownEntry 是七类互斥分类中的一项，键必须在白名单内且唯一。
type ContextBreakdownEntry struct {
	Key    string `json:"key"`
	Tokens int64  `json:"tokens"`
}

const (
	ContextUsageSchemaVersion         = 1
	ContextUsageScopeModelInput       = "model_input"
	ContextUsageScopeSession          = "session"
	ContextUsageStateAvailable        = "available"
	ContextUsageStateInvalidated      = "invalidated"
	ContextUsageSourceGatewayEstimate = "gateway_estimate"
	ContextUsageSourceProviderInput   = "provider_input"
	ContextUsageSourcePiEstimate      = "pi_estimate"
)

type ThinkingAdjustedPayload struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Reason  string `json:"reason,omitempty"`
	Attempt int    `json:"attempt,omitempty"`
}

type ModelRetryPayload struct {
	Attempt               int    `json:"attempt"`
	Step                  int    `json:"step"`
	MessageID             string `json:"messageId,omitempty"`
	ErrorCode             string `json:"errorCode,omitempty"`
	Message               string `json:"message,omitempty"`
	RouteID               string `json:"routeId,omitempty"`
	ThinkingLevel         string `json:"thinkingLevel,omitempty"`
	BoostOutputBudget     bool   `json:"boostOutputBudget,omitempty"`
	DiscardTextRunes      int    `json:"discardTextRunes,omitempty"`
	DiscardReasoningRunes int    `json:"discardReasoningRunes,omitempty"`
}

type RouteChangedPayload struct {
	FromRouteID string `json:"fromRouteId,omitempty"`
	ToRouteID   string `json:"toRouteId"`
	Step        int    `json:"step"`
}

type CanvasChangedPayload struct {
	ProjectID    string             `json:"projectId,omitempty"`
	Revision     int64              `json:"revision"`
	BaseRevision int64              `json:"baseRevision,omitempty"`
	MutationID   string             `json:"mutationId,omitempty"`
	Source       string             `json:"source,omitempty"`
	NodeIDs      []string           `json:"nodeIds,omitempty"`
	Operations   []map[string]any   `json:"operations,omitempty"`
	Undo         *CanvasUndoReceipt `json:"undo,omitempty"`
}

// CanvasUndoReceipt 是 Agent 单步画布写入成功后的精准 CAS 撤销回执。
type CanvasUndoReceipt struct {
	RunID                string `json:"runId"`
	CanvasID             string `json:"canvasId"`
	StepID               string `json:"stepId"`
	ExpectedSnapshotHash string `json:"expectedSnapshotHash"`
}

// CanvasUndonePayload 是 canvas_undone 事件的载荷。
type CanvasUndonePayload struct {
	CanvasID     string `json:"canvasId"`
	StepID       string `json:"stepId"`
	SnapshotHash string `json:"snapshotHash"`
	Revision     int64  `json:"revision"`
	Reason       string `json:"reason,omitempty"`
}

// UndoCanvasStepRequest 是 POST /api/v1/agent/runs/:id/undo 的请求体。
type UndoCanvasStepRequest struct {
	StepID               string `json:"stepId"`
	ExpectedSnapshotHash string `json:"expectedSnapshotHash"`
	Reason               string `json:"reason,omitempty"`
}

// UndoCanvasStepResponse 是 POST /api/v1/agent/runs/:id/undo 的响应体。
type UndoCanvasStepResponse struct {
	Accepted     bool   `json:"accepted"`
	CanvasID     string `json:"canvasId"`
	StepID       string `json:"stepId"`
	SnapshotHash string `json:"snapshotHash"`
	Revision     int64  `json:"revision"`
}

type RunCompletedPayload struct {
	Suggestions []string `json:"suggestions,omitempty"`
	Text        string   `json:"text,omitempty"`
	State       string   `json:"state,omitempty"`
}

type RunErrorPayload struct {
	Code  string `json:"code"`
	Error string `json:"error,omitempty"`
}

// ListRunsResponse 是 GET /api/v1/agent/runs 的返回。
type ListRunsResponse struct {
	Runs []RunSnapshot `json:"runs"`
}

// CancelRunResponse 是 POST /api/v1/agent/runs/:id/cancel 的返回。
type CancelRunResponse struct {
	Run RunSnapshot `json:"run"`
}

// DeleteConversationResponse 是 DELETE /api/v1/agent/conversations/:id?projectId=... 的返回；重复删除时 DeletedRuns 为 0。
type DeleteConversationResponse struct {
	ProjectID      string `json:"projectId"`
	ConversationID string `json:"conversationId"`
	DeletedRuns    int64  `json:"deletedRuns"`
}
