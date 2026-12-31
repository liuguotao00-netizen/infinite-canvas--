package dto

import (
	"strings"
	"time"

	taskstate "mfncanvas/internal/shared/taskstate"
)

// TaskListQuery 是任务列表查询的跨层输入 DTO。
// ActiveOnly=true 时只返回进行中任务（queued/running）；Statuses 与 ActiveOnly 同时存在时取交集。
type TaskListQuery struct {
	UserID     string
	Types      []string
	Sources    []string
	Statuses   []string
	ActiveOnly bool
	ProjectID  string
	Page       int
	PageSize   int
	Limit      int
}

// TaskBatchQuery 是按 ID 批量读取当前用户任务的输入 DTO。
type TaskBatchQuery struct {
	UserID string
	IDs    []string
}

// CanvasTaskStopInput 是停止画布/工作台任务的输入 DTO。
type CanvasTaskStopInput struct {
	UserID   string
	Kind     string
	ID       string
	Workflow bool
	Source   string
}

// MediaRecoveryInput 是用户重新排队保存失败作品的输入 DTO。
type MediaRecoveryInput struct {
	UserID string
	TaskID string
}

// VideoProxyTarget 是视频内容代理转发上游所需的最小任务目标投影，
// 携带原任务绑定的渠道 ID、单 Key 粘性 ID、模型键与上游任务号，供代理端按原 Key 鉴权拉流。
type VideoProxyTarget struct {
	ChannelID         string
	ChannelKeyID      string
	ModelKey          string
	ProviderRequestID string
}

// BillingOrderView 是 generation 任务生命周期需要的账单窄投影。
// 由 bootstrap 使用 billing 模块公开查询/写入能力转换，不跨模块引用 billing model。
type BillingOrderView struct {
	ID                         string
	UserID                     string
	TaskID                     string
	Capability                 string
	BillingMode                string
	Status                     string
	Quantity                   int64
	BusinessQuantity           int64
	ProviderRequestID          string
	AmountMicrocredits         int64
	ReservedAmountMicrocredits int64
	ActualAmountMicrocredits   int64
	RefundedAmountMicrocredits int64
	UsageAvailable             bool
	InputTokens                int64
	OutputTokens               int64
	CachedTokens               int64
	CacheWriteTokens           int64
	ImageUsageJSON             string
	// 以下字段用于执行计划核对规划账单的模型、售价策略与规则版本，不构成额外授权。
	ModelKey                        string
	ChannelID                       string
	TierID                          string
	PriceVersion                    int64
	PricePolicy                     string
	AuthorizedHoldLimitMicrocredits int64
	ChargeLimitSet                  bool
	ChargeLimitMicrocredits         int64
}

// TaskLogEntry 是生成任务写入 api_call_logs 的窄投影；由 bootstrap 注入 logs 应用写入。
type TaskLogEntry struct {
	UserID                string
	UserDisplayName       string
	TaskID                string
	TraceID               string
	RequestID             string
	BillingOrderID        string
	Source                string
	Path                  string
	Method                string
	RequestKind           string
	Model                 string
	ChannelID             string
	ChannelName           string
	ChannelKeyID          string
	ChannelKeyMasked      string
	Capability            string
	StatusCode            int
	DurationMs            int64
	FirstTokenMs          int64
	RequestBody           string
	ResponseBody          string
	Error                 string
	UpstreamURL           string
	RequestContentType    string
	Billable              bool
	VideoSeconds          int
	RouteRun              int
	GenerationContentJSON string
}

// ProviderLogMeta 是任务日志上下文归属投影。
type ProviderLogMeta struct {
	UserID                string
	TaskID                string
	TraceID               string
	RequestID             string
	BillingOrderID        string
	ChannelID             string
	ChannelName           string
	ChannelKeyID          string
	ChannelKeyMasked      string
	Model                 string
	Capability            string
	Operation             string
	ProviderRequestID     string
	VideoSeconds          int
	RouteRun              int
	GenerationContentJSON string
}

// TaskLogSnapshot 是日志模块需要的任务窄投影（脱敏/落库前）。
type TaskLogSnapshot struct {
	ID                  string
	TraceID             string
	RequestID           string
	UserID              string
	Type                string
	Status              string
	MediaStage          string
	Prompt              string
	Operation           string
	Model               string
	ProviderRequestID   string
	BillingOrderID      string
	InputJSON           string
	ResultJSON          string
	ProtocolBindingJSON string
	RouteRun            int
	StartedAt           *time.Time
}

// StoredResource 是生成结果落盘后的资源窄投影。
type StoredResource struct {
	ID         string
	URL        string
	StorageKey string
	Bytes      int64
	MimeType   string
	Width      int
	Height     int
	DurationMs int64
}

// ReadyResource 是媒体恢复登记素材时读取的就绪资源窄投影。
type ReadyResource struct {
	ID         string
	URL        string
	StorageKey string
	MimeType   string
	Size       int64
	Width      int
	Height     int
	DurationMs int64
}

// APICallLogMeta 是管理员恢复任务时需要的请求日志窄投影。
type APICallLogMeta struct {
	ID                string
	UserID            string
	TaskID            string
	Capability        string
	ProviderRequestID string
}

// TaskExecutionDiagnostic 记录执行事实，独立于节点展示态。
type TaskExecutionDiagnostic struct {
	Code              string `json:"code"`
	Phase             string `json:"phase"`
	FieldPath         string `json:"fieldPath,omitempty"`
	TaskSubmitted     bool   `json:"taskSubmitted"`
	SubmissionOutcome string `json:"submissionOutcome"`
	RetryClass        string `json:"retryClass"`
	SafeMessage       string `json:"safeMessage"`
	DiagnosticID      string `json:"diagnosticId"`
	WritebackOutcome  string `json:"writebackOutcome,omitempty"`
	WritebackReason   string `json:"writebackReason,omitempty"`
	WritebackNodeID   string `json:"writebackNodeId,omitempty"`
	WritebackMessage  string `json:"writebackMessage,omitempty"`
}

const (
	ExecutionKindStandard   = "standard"
	ExecutionKindWorkflow   = "workflow"
	ExecutionKindAgentDraft = "agent_draft"

	ProviderDispatchPending  = taskstate.DispatchPending
	ProviderDispatchSending  = taskstate.DispatchSending
	ProviderDispatchAccepted = taskstate.DispatchAccepted
	ProviderDispatchUnknown  = taskstate.DispatchUnknown

	AgentDraftRetention = 24 * time.Hour
)

// Task 统一生成任务跨层 DTO（纯 JSON 契约，持久化表模型归属 generation/model）。
type Task struct {
	ExecutionDiagnosticJSON string                   `json:"-"`
	Diagnostic              *TaskExecutionDiagnostic `json:"diagnostic,omitempty"`
	CancellationSource      string                   `json:"cancellationSource,omitempty"`
	CancellationActorID     string                   `json:"cancellationActorId,omitempty"`
	CancellationRequestedAt *time.Time               `json:"cancellationRequestedAt,omitempty"`
	ID                      string                   `json:"id"`
	TraceID                 string                   `json:"-"`
	RequestID               string                   `json:"-"`
	UserID                  string                   `json:"userId"`
	// IdempotencyKey 是账号内稳定操作键；与 UserID 组成唯一约束，关闭计费时仍防重。
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	// RequestHash 是任务内容指纹，不含临时签名、报价或服务端随机值。
	RequestHash string `json:"-"`
	// ClientTaskID 仅做前端占位映射，不再充当数据库主键。
	ClientTaskID string `json:"clientTaskId,omitempty"`
	// ExecutionKind 由服务端指定：standard / workflow / agent_draft，决定唯一执行者。
	ExecutionKind string `json:"executionKind,omitempty"`
	// UserHiddenAt 非空表示用户已从历史移除；不用 GORM 软删，内部 worker 仍可见。
	UserHiddenAt *time.Time `json:"-"`
	// ContentExpiresAt 管理正文可取回期限；草稿成功完成后为 completed_at+24h。
	ContentExpiresAt *time.Time `json:"contentExpiresAt,omitempty"`
	ContentPurgedAt  *time.Time `json:"-"`
	// ProviderSubmitKey 是同一尝试向上游提交的稳定请求键，恢复时必须复用。
	ProviderSubmitKey string `json:"-"`
	// ProviderDispatchState 记录发送阶段：pending / sending / accepted / unknown。
	ProviderDispatchState  string               `json:"-"`
	ProjectID              string               `json:"projectId"`
	Source                 string               `json:"source,omitempty"`
	Type                   string               `json:"type"`
	Status                 taskstate.TaskStatus `json:"status"`
	Stage                  string               `json:"stage"`
	Progress               int                  `json:"progress"`
	Prompt                 string               `json:"prompt"`
	Operation              string               `json:"operation"`
	AgentTurnID            string               `json:"agentTurnId,omitempty"`
	VideoSeconds           int                  `json:"videoSeconds,omitempty"`
	Provider               string               `json:"provider"`
	Model                  string               `json:"model"`
	LogicalModelID         string               `json:"logicalModelId,omitempty"`
	LogicalModelRevisionID string               `json:"logicalModelRevisionId,omitempty"`
	RouteID                string               `json:"routeId,omitempty"`
	ChannelModelID         string               `json:"channelModelId,omitempty"`
	ChannelKeyID           string               `json:"channelKeyId,omitempty"`
	ProtocolBindingJSON    string               `json:"-"`
	// WorkflowPlanJSON 持久化 Prepare 阶段生成的不可变工作流执行计划，Submit 只读取不重算。
	WorkflowPlanJSON string `json:"-"`
	// RouteRun 只在用户主动重试时递增；worker 租约恢复不应创建新的路由选择世代。
	RouteRun                  int                            `json:"-"`
	BillingOrderID            string                         `json:"billingOrderId,omitempty"`
	ProviderRequestID         string                         `json:"providerRequestId,omitempty"`
	ProviderCancelStatus      taskstate.ProviderCancelStatus `json:"providerCancelStatus,omitempty"`
	ProviderCancelError       string                         `json:"providerCancelError,omitempty"`
	ProviderCancelAttempts    int                            `json:"providerCancelAttempts,omitempty"`
	ProviderCancelRequestedAt *time.Time                     `json:"providerCancelRequestedAt,omitempty"`
	ProviderCancelledAt       *time.Time                     `json:"providerCancelledAt,omitempty"`
	ProviderCancelNextCheckAt *time.Time                     `json:"providerCancelNextCheckAt,omitempty"`
	PollStage                 string                         `json:"pollStage,omitempty"`
	NextPollAt                *time.Time                     `json:"nextPollAt,omitempty"`
	LeaseOwner                string                         `json:"-"`
	LeaseExpiresAt            *time.Time                     `json:"-"`
	InputJSON                 string                         `json:"inputJson"`
	ResultJSON                string                         `json:"resultJson"`
	MediaRecoveryJSON         string                         `json:"-"`
	// SettlementEvidenceJSON 是成功/失败终态计费依据快照（token 用量、音频实测时长/证据来源、视频秒数等），
	// 由任务终态事务写入；后台对账 worker 只读取该快照重放结算，不读取旧 ResultJSON。
	SettlementEvidenceJSON string     `json:"-"`
	MediaStage             string     `json:"mediaStage,omitempty"`
	CanRecoverMedia        bool       `json:"canRecoverMedia,omitempty"`
	TextDraft              string     `json:"textDraft,omitempty"`
	Error                  string     `json:"error"`
	Attempts               int        `json:"attempts"`
	StartedAt              *time.Time `json:"startedAt"`
	CompletedAt            *time.Time `json:"completedAt"`
	CreatedAt              time.Time  `json:"createdAt"`
	CreatedAtEpoch         int64      `json:"-"`
	UpdatedAt              time.Time  `json:"updatedAt"`
	StorageBytes           int64      `json:"-"`
}

// TurnBudgetLimits 是跨模块只读的 Agent 轮次授权上限与有效期快照，用于同步自动切线时复核本轮预算。
type TurnBudgetLimits struct {
	MaxCreditsMicrocredits int64     `json:"maxCreditsMicrocredits"`
	MaxGenerationTasks     int       `json:"maxGenerationTasks"`
	MaxVideoSeconds        int       `json:"maxVideoSeconds"`
	ExpiresAt              time.Time `json:"expiresAt"`
}

// FillTaskIdentityDefaults 为测试直写与仓储创建补齐非空身份字段，避免唯一约束把空键撞在一起。
func FillTaskIdentityDefaults(task *Task) {
	if task == nil {
		return
	}
	if strings.TrimSpace(task.IdempotencyKey) == "" {
		task.IdempotencyKey = strings.TrimSpace(task.ID)
	}
	if strings.TrimSpace(task.RequestHash) == "" {
		task.RequestHash = strings.TrimSpace(task.ID)
	}
	if strings.TrimSpace(task.ExecutionKind) == "" {
		switch strings.ToLower(strings.TrimSpace(task.Provider)) {
		case "runninghub", "comfyui":
			task.ExecutionKind = ExecutionKindWorkflow
		default:
			task.ExecutionKind = ExecutionKindStandard
		}
	}
	if strings.TrimSpace(task.ProviderSubmitKey) == "" {
		task.ProviderSubmitKey = strings.TrimSpace(task.ID)
	}
	if strings.TrimSpace(task.ProviderDispatchState) == "" {
		task.ProviderDispatchState = ProviderDispatchPending
	}
}
