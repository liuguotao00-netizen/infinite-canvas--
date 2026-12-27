package model

import "time"

// ActionIntent 在准备时冻结，决策与执行不得反向修改该行。
type ActionIntent struct {
	StepID            string `gorm:"size:100" json:"stepId,omitempty"`
	StepVersion       int64  `gorm:"not null" json:"stepVersion,omitempty"`
	PermissionVersion int64  `gorm:"not null" json:"permissionVersion"`
	InputHash         string `gorm:"size:64" json:"-"`
	ID                string `gorm:"primaryKey;size:64" json:"intentId"`
	ActionKey         string `gorm:"uniqueIndex;size:64;not null" json:"actionKey"`
	UserID            string `gorm:"size:80;not null;index:idx_intent_scope,priority:1" json:"-"`
	ProjectID         string `gorm:"size:80;not null;index:idx_intent_scope,priority:2" json:"projectId"`
	ConversationID    string `gorm:"size:80;not null;index:idx_intent_scope,priority:3" json:"conversationId"`
	Runtime           string `gorm:"size:12;not null" json:"runtime"`
	RunID             string `gorm:"size:80;not null;index" json:"runId"`
	CallID            string `gorm:"size:190;not null" json:"callId"`
	Tool              string `gorm:"size:80;not null" json:"tool"`
	Stage             string `gorm:"size:24;not null" json:"stage"`
	Version           int64  `gorm:"not null" json:"version"`
	Revision          int64  `gorm:"not null" json:"revision"`
	PolicyRevision    int64  `gorm:"not null" json:"policyRevision"`
	Command           string `gorm:"type:text;not null" json:"command"`
	Digest            string `gorm:"size:64;not null" json:"digest"`
	// 审批后续跑持久领取/租约：同一授权只有一个续跑者，失联由过期接管。
	FollowupOwner     string     `gorm:"size:120" json:"-"`
	FollowupEpoch     int64      `gorm:"not null;default:0" json:"-"`
	FollowupExpiresAt *time.Time `json:"-"`
	CreatedAt         time.Time  `json:"createdAt"`
}

func (ActionIntent) TableName() string { return "agent_action_intents" }

// Approval 只允许一次从 pending 到终态的条件更新。
type Approval struct {
	ID          string     `gorm:"primaryKey;size:64" json:"approvalId"`
	IntentID    string     `gorm:"uniqueIndex;size:64;not null" json:"intentId"`
	State       string     `gorm:"size:24;not null" json:"state"`
	ExpiresAt   time.Time  `gorm:"not null" json:"expiresAt"`
	DecidedAt   *time.Time `json:"decidedAt,omitempty"`
	Actor       string     `gorm:"size:80" json:"actor,omitempty"`
	DecisionKey string     `gorm:"size:100" json:"-"`
	Reason      string     `gorm:"type:text" json:"reason,omitempty"`
	// Source 记录逐笔收费授权来源（manual/auto）；由服务端写入，客户端不能指定。
	Source string `gorm:"size:16" json:"source,omitempty"`
}

func (Approval) TableName() string { return "agent_approvals" }

// ExecutionAttempt 与意图一对一，认领丢失后只允许查原键。
type ExecutionAttempt struct {
	StepID      string    `gorm:"size:100" json:"stepId,omitempty"`
	StepVersion int64     `gorm:"not null" json:"stepVersion,omitempty"`
	ID          string    `gorm:"primaryKey;size:64" json:"attemptId"`
	IntentID    string    `gorm:"uniqueIndex;size:64;not null" json:"intentId"`
	State       string    `gorm:"size:24;not null" json:"state"`
	Receipt     string    `gorm:"type:text" json:"receipt,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (ExecutionAttempt) TableName() string { return "agent_execution_attempts" }

// SessionPermission 使用单调版本，权限变更不能复活旧决定。
type SessionPermission struct {
	UserID                 string `gorm:"primaryKey;size:80" json:"-"`
	ProjectID              string `gorm:"primaryKey;size:80" json:"projectId"`
	ConversationID         string `gorm:"primaryKey;size:80" json:"conversationId"`
	Mode                   string `gorm:"size:24;not null" json:"mode"`
	Version                int64  `gorm:"not null" json:"version"`
	MaxCreditsMicrocredits int64  `gorm:"not null;default:0" json:"maxCreditsMicrocredits"`
	MaxGenerationTasks     int    `gorm:"not null;default:0" json:"maxGenerationTasks"`
	MaxVideoSeconds        int    `gorm:"not null;default:0" json:"maxVideoSeconds"`
}

func (SessionPermission) TableName() string { return "agent_session_permissions" }
