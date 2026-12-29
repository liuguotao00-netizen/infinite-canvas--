package dto

import "time"

const (
	RunStatusQueued          = "queued"
	RunStatusRunning         = "running"
	RunStatusWaitingApproval = "waiting_approval"
	RunStatusWaitingInput    = "waiting_input"
	RunStatusWaitingMedia    = "waiting_media"
	RunStatusCompleted       = "completed"
	RunStatusFailed          = "failed"
	RunStatusCancelled       = "cancelled"
)

// ExecutionAttempt 状态常量：显式区分已提交在途 running 与提交边界未知 unconfirmed。
const (
	AttemptStateWaiting     = "waiting"
	AttemptStateReady       = "ready"
	AttemptStateClaimed     = "claimed"
	AttemptStateRunning     = "running"
	AttemptStateUnconfirmed = "unconfirmed"
	AttemptStateCompleted   = "completed"
	AttemptStateFailed      = "failed"
	AttemptStateClosed      = "closed"
)

// MediaBatch 阶段与条目状态常量。
const (
	MediaBatchPhaseApproval   = "approval"
	MediaBatchPhaseCanary     = "canary"
	MediaBatchPhaseCanaryDone = "canary_done"
	MediaBatchPhaseRunning    = "running"
	MediaBatchPhaseDone       = "done"

	MediaBatchItemPending    = "pending"
	MediaBatchItemSubmitting = "submitting" // 仅后端内部过渡态：已先占 ClientTaskID 落盘，正调用上游建单；对外投影仍映射为 submitted
	MediaBatchItemSubmitted  = "submitted"
	MediaBatchItemSucceeded  = "succeeded"
	MediaBatchItemFailed     = "failed"
	MediaBatchItemCancelled  = "cancelled"
)

// AgentRun 是一次 Agent 运行的跨层 DTO（持久化表模型归属 agent/model）。
type AgentRun struct {
	ID                 string  `json:"id"`
	UserID             string  `json:"userId"`
	ProjectID          string  `json:"projectId"`
	ConversationID     string  `json:"conversationId"`
	Status             string  `json:"status"`
	IdempotencyKey     string  `json:"idempotencyKey"`
	RequestHash        string  `json:"-"`
	ModelSelectionJSON string  `json:"-"`
	ThinkingLevel      string  `json:"thinkingLevel"`
	AgentTurnID        string  `json:"agentTurnId"`
	MaxCredits         float64 `json:"maxCredits"`
	MaxSteps           int     `json:"maxSteps"`
	MaxGenerationTasks int     `json:"maxGenerationTasks"`
	MaxVideoSeconds    int     `json:"maxVideoSeconds"`
	// 服务端签发的轮次预算元数据：预算版本、绑定权限版本与有效期；计划/审批/消费均按此复核。
	BudgetVersion           int64      `json:"-"`
	BudgetPermissionVersion int64      `json:"-"`
	BudgetExpiresAt         *time.Time `json:"budgetExpiresAt,omitempty"`
	StateJSON               string     `json:"-"`
	Revision                int64      `json:"revision"`
	ActiveTaskID            string     `json:"activeTaskId,omitempty"`
	ErrorCode               string     `json:"errorCode,omitempty"`
	Error                   string     `json:"error,omitempty"`
	LeaseOwner              string     `json:"leaseOwner,omitempty"`
	LeaseEpoch              int64      `json:"leaseEpoch"`
	LeaseExpiresAt          *time.Time `json:"leaseExpiresAt,omitempty"`
	HeartbeatAt             *time.Time `json:"heartbeatAt,omitempty"`
	OwnerStartedAt          *time.Time `json:"ownerStartedAt,omitempty"`
	// WaitingCallID 是 Run 当前唯一阻塞等待指针；ResumeWaitingCallID/ResumeEpoch 是已领取待确认消费的恢复标识。
	WaitingCallID       string     `json:"waitingCallId,omitempty"`
	ResumeWaitingCallID string     `json:"resumeWaitingCallId,omitempty"`
	ResumeEpoch         int64      `json:"resumeEpoch,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
	CompletedAt         *time.Time `json:"completedAt,omitempty"`
}

// AgentRunEvent 是 append-only 事件日志的跨层 DTO（持久化表模型归属 agent/model）。
type AgentRunEvent struct {
	RunID       string    `json:"runId"`
	Sequence    int64     `json:"sequence"`
	Kind        string    `json:"kind"`
	PayloadJSON string    `json:"payloadJson"`
	CreatedAt   time.Time `json:"createdAt"`
}

// AgentToolCall 是 Bridge /tool 幂等调用与重放结果的跨层 DTO（持久化表模型归属 agent/model）。
type AgentToolCall struct {
	ID            string    `json:"id"`
	RunID         string    `json:"runId"`
	CallID        string    `json:"callId"`
	ToolName      string    `json:"toolName"`
	ArgumentsJSON string    `json:"argumentsJson"`
	ResultJSON    string    `json:"resultJson"`
	Status        string    `json:"status"`
	Outcome       string    `json:"outcome,omitempty"`
	ErrorClass    string    `json:"errorClass,omitempty"`
	GroupID       string    `json:"groupId,omitempty"`
	Attempt       int       `json:"attempt,omitempty"`
	MaxAttempts   int       `json:"maxAttempts,omitempty"`
	WaitingCallID string    `json:"waitingCallId,omitempty"`
	LeaseEpoch    int64     `json:"leaseEpoch"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
