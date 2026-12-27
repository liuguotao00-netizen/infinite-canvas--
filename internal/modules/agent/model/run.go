package model

import "time"

// AgentRun 是一次持久化 Agent 运行。lease_* 字段用于多实例防双执行 fencing。
type AgentRun struct {
	ID                 string  `json:"id" gorm:"primaryKey;size:64"`
	UserID             string  `json:"userId" gorm:"size:64;not null;uniqueIndex:ux_agent_runs_user_idempotency,priority:1;index:idx_agent_runs_user_conv_created,priority:1"`
	ProjectID          string  `json:"projectId" gorm:"size:80;index;not null"`
	ConversationID     string  `json:"conversationId" gorm:"size:80;index;not null;index:idx_agent_runs_user_conv_created,priority:2"`
	Status             string  `json:"status" gorm:"size:24;index;not null"`
	IdempotencyKey     string  `json:"idempotencyKey" gorm:"size:190;not null;uniqueIndex:ux_agent_runs_user_idempotency,priority:2"`
	RequestHash        string  `json:"-" gorm:"size:64;not null"`
	ModelSelectionJSON string  `json:"-" gorm:"type:text"`
	ThinkingLevel      string  `json:"thinkingLevel" gorm:"size:24"`
	AgentTurnID        string  `json:"agentTurnId" gorm:"size:80;index"`
	MaxCredits         float64 `json:"maxCredits" gorm:"not null;default:0"`
	MaxSteps           int     `json:"maxSteps" gorm:"not null;default:0"`
	MaxGenerationTasks int     `json:"maxGenerationTasks" gorm:"not null;default:0"`
	MaxVideoSeconds    int     `json:"maxVideoSeconds" gorm:"not null;default:0"`
	// 服务端签发的轮次预算元数据：预算版本、绑定权限版本与有效期；计划/审批/消费均按此复核。
	BudgetVersion           int64      `json:"-" gorm:"not null;default:1"`
	BudgetPermissionVersion int64      `json:"-" gorm:"not null;default:0"`
	BudgetExpiresAt         *time.Time `json:"budgetExpiresAt,omitempty" gorm:"index"`
	StateJSON               string     `json:"-" gorm:"type:text"`
	Revision                int64      `json:"revision" gorm:"not null;default:1"`
	ActiveTaskID            string     `json:"activeTaskId,omitempty" gorm:"size:80"`
	ErrorCode               string     `json:"errorCode,omitempty" gorm:"size:80"`
	Error                   string     `json:"error,omitempty" gorm:"type:text"`
	LeaseOwner              string     `json:"leaseOwner,omitempty" gorm:"size:120;index"`
	LeaseEpoch              int64      `json:"leaseEpoch" gorm:"not null;default:0"`
	LeaseExpiresAt          *time.Time `json:"leaseExpiresAt,omitempty" gorm:"index"`
	HeartbeatAt             *time.Time `json:"heartbeatAt,omitempty"`
	OwnerStartedAt          *time.Time `json:"ownerStartedAt,omitempty"`
	// WaitingCallID 是 Run 当前唯一阻塞等待指针；ResumeWaitingCallID/ResumeEpoch 是已领取待确认消费的恢复标识。
	WaitingCallID       string     `json:"waitingCallId,omitempty" gorm:"size:64;index"`
	ResumeWaitingCallID string     `json:"resumeWaitingCallId,omitempty" gorm:"size:64"`
	ResumeEpoch         int64      `json:"resumeEpoch,omitempty" gorm:"not null;default:0"`
	CreatedAt           time.Time  `json:"createdAt" gorm:"index;index:idx_agent_runs_user_conv_created,priority:3"`
	UpdatedAt           time.Time  `json:"updatedAt"`
	CompletedAt         *time.Time `json:"completedAt,omitempty"`
}

// AgentRunEvent 是 append-only 事件日志，是 SSE 重放与 Run 状态投影的唯一来源。
type AgentRunEvent struct {
	RunID       string    `json:"runId" gorm:"primaryKey;size:64"`
	Sequence    int64     `json:"sequence" gorm:"primaryKey"`
	Kind        string    `json:"kind" gorm:"size:64;index;not null"`
	PayloadJSON string    `json:"payloadJson" gorm:"type:text"`
	CreatedAt   time.Time `json:"createdAt"`
}

// AgentPiSession 保存 Pi Session JSONL 快照，是模型上下文恢复的唯一来源。
type AgentPiSession struct {
	ID             string    `json:"id" gorm:"primaryKey;size:64"`
	ConversationID string    `json:"conversationId" gorm:"size:80;index;not null"`
	RunID          string    `json:"runId" gorm:"size:64;not null;uniqueIndex:ux_agent_pi_sessions_run_revision,priority:1"`
	Revision       int64     `json:"revision" gorm:"not null;default:1;uniqueIndex:ux_agent_pi_sessions_run_revision,priority:2"`
	SessionJSONL   string    `json:"sessionJsonl" gorm:"column:session_jsonl;type:text"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// AgentToolCall 记录 Bridge /tool 的幂等调用与重放结果。
type AgentToolCall struct {
	ID            string    `json:"id" gorm:"primaryKey;size:64"`
	RunID         string    `json:"runId" gorm:"size:64;not null;uniqueIndex:ux_agent_tool_calls_run_call,priority:1"`
	CallID        string    `json:"callId" gorm:"size:128;not null;uniqueIndex:ux_agent_tool_calls_run_call,priority:2"`
	ToolName      string    `json:"toolName" gorm:"size:80;not null"`
	ArgumentsJSON string    `json:"argumentsJson" gorm:"type:text"`
	ResultJSON    string    `json:"resultJson" gorm:"type:text"`
	Status        string    `json:"status" gorm:"size:24;not null"`
	Outcome       string    `json:"outcome,omitempty" gorm:"size:32"`
	ErrorClass    string    `json:"errorClass,omitempty" gorm:"size:32"`
	GroupID       string    `json:"groupId,omitempty" gorm:"size:80"`
	Attempt       int       `json:"attempt,omitempty" gorm:"not null;default:0"`
	MaxAttempts   int       `json:"maxAttempts,omitempty" gorm:"not null;default:0"`
	WaitingCallID string    `json:"waitingCallId,omitempty" gorm:"size:64"`
	LeaseEpoch    int64     `json:"leaseEpoch" gorm:"not null;default:0"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
