package model

import (
	"strconv"
	"time"
)

// StageKey 是等待阶段的稳定标识：waitingCallId + formId + formVersion。
// Pi 注入恢复消息与快照校验都携带该标识，旧阶段不能消费新阶段。
func (w *WaitingCall) StageKey() string {
	if w == nil {
		return ""
	}
	return w.ID + ":" + w.FormID + ":" + strconv.FormatInt(w.FormVersion, 10)
}

// WaitingCall 持久化等待用户表单的模型工具调用；与 Pi JSONL、长期记忆、检查点分开。
// 同一 run_id + call_id 只允许一条；同一表单只绑定一条等待调用。
type WaitingCall struct {
	ID             string `json:"id" gorm:"primaryKey;size:64"`
	UserID         string `json:"-" gorm:"size:80;not null;index:idx_agent_waiting_scope,priority:1"`
	ProjectID      string `json:"projectId" gorm:"size:80;not null;index:idx_agent_waiting_scope,priority:2"`
	ConversationID string `json:"conversationId" gorm:"size:80;not null;index:idx_agent_waiting_scope,priority:3"`
	Runtime        string `json:"runtime" gorm:"size:12;not null"`
	Kind           string `json:"kind" gorm:"size:24;not null;default:'form';index:idx_agent_waiting_calls_kind_status,priority:1"`
	RunID          string `json:"runId" gorm:"size:80;not null;uniqueIndex:ux_agent_waiting_run_call,priority:1"`
	CallID         string `json:"callId" gorm:"size:190;not null;uniqueIndex:ux_agent_waiting_run_call,priority:2"`
	ToolName       string `json:"tool" gorm:"size:80;not null"`
	FormID         string `json:"formId" gorm:"size:64;not null;uniqueIndex"`
	FormVersion    int64  `json:"formVersion" gorm:"not null"`
	TaskID         string `json:"taskId,omitempty" gorm:"size:80;not null;default:''"`
	BatchID        string `json:"batchId,omitempty" gorm:"size:64;not null;default:''"`
	Status         string `json:"status" gorm:"size:24;not null;index:idx_agent_waiting_calls_status_updated,priority:1;index:idx_agent_waiting_calls_kind_status,priority:2"`
	ArgumentsJSON  string `json:"-" gorm:"type:text"`
	ResumeJSON     string `json:"-" gorm:"type:text"`
	ResumeEpoch    int64  `json:"-" gorm:"not null;default:0"`
	// InjectedAt/InjectedSessionRevision 只证明恢复消息已写入有效会话快照；ConsumedAt 证明后续模型步已消费。
	InjectedAt              *time.Time `json:"-" gorm:"index"`
	InjectedSessionRevision int64      `json:"-" gorm:"not null;default:0"`
	ConsumedAt              *time.Time `json:"-"`
	CloseReason             string     `json:"closeReason,omitempty" gorm:"size:120"`
	ExpiresAt               time.Time  `json:"expiresAt"`
	ResolvedAt              *time.Time `json:"resolvedAt,omitempty"`
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt" gorm:"index:idx_agent_waiting_calls_status_updated,priority:2"`
}

func (WaitingCall) TableName() string { return "agent_waiting_calls" }

// ProjectCheckpoint 是确定性的项目事实检查点：由当前画布版本、审批回执与计划归约得到。
// 与长期记忆、Pi JSONL、实时事实分开；摘要不代表授权，恢复时始终重查当前权威状态。
type ProjectCheckpoint struct {
	UserID         string    `json:"-" gorm:"primaryKey;size:80"`
	ProjectID      string    `json:"projectId" gorm:"primaryKey;size:80"`
	ConversationID string    `json:"conversationId" gorm:"primaryKey;size:80"`
	Version        int64     `json:"version" gorm:"not null;default:1"`
	Hash           string    `json:"hash" gorm:"size:64"`
	PayloadJSON    string    `json:"-" gorm:"type:text"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (ProjectCheckpoint) TableName() string { return "agent_project_checkpoints" }
