package initschema

import (
	"time"
)

type TaskStatus string
type ProviderCancelStatus string

const (
	TaskStatusQueued     TaskStatus = "queued"
	TaskStatusRunning    TaskStatus = "running"
	TaskStatusSucceeded  TaskStatus = "succeeded"
	TaskStatusFailed     TaskStatus = "failed"
	TaskStatusCancelled  TaskStatus = "cancelled"
	TaskStatusTextReplay TaskStatus = "text_replay"

	ProviderCancelStatusRequested ProviderCancelStatus = "requested"
	ProviderCancelStatusConfirmed ProviderCancelStatus = "confirmed"
	ProviderCancelStatusUncertain ProviderCancelStatus = "uncertain"

	TaskCancellationUserRequest   = "user_request"
	TaskCancellationWorkerContext = "worker_context"
)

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

// Task 统一生成任务。图片、音频、文本、视频都写这张表。
type Task struct {
	ExecutionDiagnosticJSON string                   `json:"-" gorm:"type:text"`
	Diagnostic              *TaskExecutionDiagnostic `json:"diagnostic,omitempty" gorm:"-"`
	CancellationSource      string                   `json:"cancellationSource,omitempty" gorm:"size:40"`
	CancellationActorID     string                   `json:"cancellationActorId,omitempty" gorm:"size:64"`
	CancellationRequestedAt *time.Time               `json:"cancellationRequestedAt,omitempty"`
	ID                      string                   `json:"id" gorm:"primaryKey;size:64"`
	TraceID                 string                   `json:"-" gorm:"index;size:96"`
	RequestID               string                   `json:"-" gorm:"index;size:96"`
	UserID                  string                   `json:"userId" gorm:"index;size:64;uniqueIndex:ux_tasks_user_idempotency,priority:1;index:idx_tasks_user_created,priority:1;index:idx_tasks_user_project_created,priority:1;index:idx_tasks_user_status_created,priority:1;index:idx_tasks_user_visible,priority:1;index:idx_tasks_user_client,priority:1;index:idx_tasks_user_drafts,priority:1"`
	// IdempotencyKey 是账号内稳定操作键；与 UserID 组成唯一约束，关闭计费时仍防重。
	IdempotencyKey string `json:"idempotencyKey,omitempty" gorm:"size:190;not null;uniqueIndex:ux_tasks_user_idempotency,priority:2"`
	// RequestHash 是任务内容指纹，不含临时签名、报价或服务端随机值。
	RequestHash string `json:"-" gorm:"size:64;not null"`
	// ClientTaskID 仅做前端占位映射，不再充当数据库主键。
	ClientTaskID string `json:"clientTaskId,omitempty" gorm:"size:80;index:idx_tasks_user_client,priority:2"`
	// ExecutionKind 由服务端指定：standard / workflow / agent_draft，决定唯一执行者。
	ExecutionKind string `json:"executionKind,omitempty" gorm:"size:24;not null;index:idx_tasks_execution_claim,priority:1;index:idx_tasks_user_drafts,priority:2"`
	// UserHiddenAt 非空表示用户已从历史移除；不用 GORM 软删，内部 worker 仍可见。
	UserHiddenAt *time.Time `json:"-" gorm:"index:idx_tasks_user_visible,priority:2"`
	// ContentExpiresAt 管理正文可取回期限；草稿成功完成后为 completed_at+24h。
	ContentExpiresAt *time.Time `json:"contentExpiresAt,omitempty" gorm:"index:idx_tasks_content_expiry,priority:1"`
	ContentPurgedAt  *time.Time `json:"-"`
	// ProviderSubmitKey 是同一尝试向上游提交的稳定请求键，恢复时必须复用。
	ProviderSubmitKey string `json:"-" gorm:"size:80"`
	// ProviderDispatchState 记录发送阶段：pending / sending / accepted / unknown。
	ProviderDispatchState  string     `json:"-" gorm:"size:32"`
	ProjectID              string     `json:"projectId" gorm:"index;size:80;index:idx_tasks_user_project_created,priority:2"`
	Source                 string     `json:"source,omitempty" gorm:"index;size:64"`
	Type                   string     `json:"type" gorm:"index;size:64"`
	Status                 TaskStatus `json:"status" gorm:"index;size:24;index:idx_tasks_status_created,priority:1;index:idx_tasks_user_status_created,priority:2;index:idx_tasks_claim,priority:1;index:idx_tasks_provider_cancel,priority:1;index:idx_tasks_execution_claim,priority:2"`
	Stage                  string     `json:"stage" gorm:"size:80"`
	Progress               int        `json:"progress"`
	Prompt                 string     `json:"prompt" gorm:"type:text"`
	Operation              string     `json:"operation" gorm:"size:64"`
	Provider               string     `json:"provider" gorm:"size:64"`
	Model                  string     `json:"model" gorm:"size:120"`
	LogicalModelID         string     `json:"logicalModelId,omitempty" gorm:"size:64;index"`
	LogicalModelRevisionID string     `json:"logicalModelRevisionId,omitempty" gorm:"size:64;index"`
	RouteID                string     `json:"routeId,omitempty" gorm:"size:64;index"`
	ChannelModelID         string     `json:"channelModelId,omitempty" gorm:"size:64;index"`
	ProtocolBindingJSON    string     `json:"-" gorm:"type:text"`
	// WorkflowPlanJSON 持久化 Prepare 阶段生成的不可变工作流执行计划，Submit 只读取不重算。
	WorkflowPlanJSON string `json:"-" gorm:"type:text"`
	// RouteRun 只在用户主动重试时递增；worker 租约恢复不应创建新的路由选择世代。
	RouteRun                  int                  `json:"-" gorm:"index"`
	BillingOrderID            string               `json:"billingOrderId,omitempty" gorm:"index;size:64"`
	ProviderRequestID         string               `json:"providerRequestId,omitempty" gorm:"index;size:160"`
	ProviderCancelStatus      ProviderCancelStatus `json:"providerCancelStatus,omitempty" gorm:"index;size:24;index:idx_tasks_provider_cancel,priority:2"`
	ProviderCancelError       string               `json:"providerCancelError,omitempty" gorm:"type:text"`
	ProviderCancelAttempts    int                  `json:"providerCancelAttempts,omitempty"`
	ProviderCancelRequestedAt *time.Time           `json:"providerCancelRequestedAt,omitempty"`
	ProviderCancelledAt       *time.Time           `json:"providerCancelledAt,omitempty"`
	ProviderCancelNextCheckAt *time.Time           `json:"providerCancelNextCheckAt,omitempty" gorm:"index:idx_tasks_provider_cancel,priority:3"`
	PollStage                 string               `json:"pollStage,omitempty" gorm:"size:32"`
	NextPollAt                *time.Time           `json:"nextPollAt,omitempty" gorm:"index"`
	LeaseOwner                string               `json:"-" gorm:"index;size:120"`
	LeaseExpiresAt            *time.Time           `json:"-" gorm:"index;index:idx_tasks_claim,priority:2"`
	InputJSON                 string               `json:"inputJson" gorm:"type:text"`
	ResultJSON                string               `json:"resultJson" gorm:"type:text"`
	MediaRecoveryJSON         string               `json:"-" gorm:"type:text"`
	// SettlementEvidenceJSON 是终态计费依据快照（token 用量、音频实测时长/证据来源、视频秒数等）。
	SettlementEvidenceJSON string     `json:"-" gorm:"type:text"`
	MediaStage             string     `json:"mediaStage,omitempty" gorm:"size:24"`
	CanRecoverMedia        bool       `json:"canRecoverMedia,omitempty" gorm:"-"`
	TextDraft              string     `json:"textDraft,omitempty" gorm:"type:text"`
	Error                  string     `json:"error" gorm:"type:text"`
	Attempts               int        `json:"attempts"`
	StartedAt              *time.Time `json:"startedAt"`
	CompletedAt            *time.Time `json:"completedAt" gorm:"index:idx_tasks_user_drafts,priority:3"`
	CreatedAt              time.Time  `json:"createdAt" gorm:"index:idx_tasks_user_created,priority:2;index:idx_tasks_status_created,priority:2;index:idx_tasks_claim,priority:3;index:idx_tasks_user_project_created,priority:3;index:idx_tasks_user_status_created,priority:3;index:idx_tasks_user_visible,priority:3;index:idx_tasks_content_expiry,priority:2"`
	CreatedAtEpoch         int64      `json:"-" gorm:"index:idx_tasks_created_epoch"`
	UpdatedAt              time.Time  `json:"updatedAt"`
	StorageBytes           int64      `json:"-" gorm:"not null;default:0;index:idx_tasks_user_storage,priority:2"`
}

// RouteAttempt 记录一次供应线路尝试；失败换路时追加，不改写既有快照。
type RouteAttempt struct {
	ID                  string     `json:"id" gorm:"primaryKey;size:64"`
	TaskID              string     `json:"taskId" gorm:"size:64;index;uniqueIndex:idx_route_attempt_run_number,priority:1"`
	RouteRun            int        `json:"routeRun" gorm:"index;uniqueIndex:idx_route_attempt_run_number,priority:2"`
	AttemptNumber       int        `json:"attemptNumber" gorm:"uniqueIndex:idx_route_attempt_run_number,priority:3"`
	RouteID             string     `json:"routeId" gorm:"size:64;index"`
	ChannelModelID      string     `json:"channelModelId" gorm:"size:64;index"`
	ChannelID           string     `json:"channelId" gorm:"size:64;index"`
	Status              string     `json:"status" gorm:"size:32;index"`
	DispatchState       string     `json:"dispatchState" gorm:"size:32;index"`
	ProviderRequestID   string     `json:"providerRequestId" gorm:"size:160;index"`
	ProtocolBindingJSON string     `json:"-" gorm:"type:text"`
	FailureCode         string     `json:"failureCode" gorm:"size:80"`
	FailureMessage      string     `json:"failureMessage" gorm:"size:1000"`
	StartedAt           time.Time  `json:"startedAt"`
	CompletedAt         *time.Time `json:"completedAt"`
}

// TaskLog 任务执行日志行。
type TaskLog struct {
	ID        string    `json:"id" gorm:"primaryKey;size:64"`
	UserID    string    `json:"userId" gorm:"index;size:64"`
	TaskID    string    `json:"taskId" gorm:"index;size:64"`
	Level     string    `json:"level" gorm:"size:24"`
	Message   string    `json:"message"`
	Payload   string    `json:"payload" gorm:"type:text"`
	CreatedAt time.Time `json:"createdAt"`
}
