package model

import "time"

// TurnBudget 是服务端签发、版本化的外部轮次硬预算记录。
// 作用域按 user+project+conversation+runtime 唯一：更换 execution/run ID 仍落同一记录，
// 不能通过新执行身份重置额度或累计用量；API Run 的预算字段保存在 agent_runs 行上。
type TurnBudget struct {
	ScopeKey               string    `json:"scopeKey" gorm:"primaryKey;size:200"`
	UserID                 string    `json:"-" gorm:"size:80;not null;index"`
	ProjectID              string    `json:"projectId" gorm:"size:80;not null;index"`
	ConversationID         string    `json:"conversationId" gorm:"size:80;not null;index"`
	Runtime                string    `json:"runtime" gorm:"size:12;not null"`
	ExecutionID            string    `json:"-" gorm:"size:120;not null"`
	RunID                  string    `json:"-" gorm:"size:80;not null;index"`
	AgentTurnID            string    `json:"-" gorm:"size:80;not null;index"`
	PermissionVersion      int64     `json:"permissionVersion" gorm:"not null;default:0"`
	Version                int64     `json:"version" gorm:"not null;default:1"`
	Source                 string    `json:"source" gorm:"size:24;not null"`
	MaxCreditsMicrocredits int64     `json:"maxCreditsMicrocredits" gorm:"not null;default:0"`
	MaxGenerationTasks     int       `json:"maxGenerationTasks" gorm:"not null;default:0"`
	MaxVideoSeconds        int       `json:"maxVideoSeconds" gorm:"not null;default:0"`
	ExpiresAt              time.Time `json:"expiresAt" gorm:"not null;index"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

func (TurnBudget) TableName() string { return "agent_turn_budgets" }
