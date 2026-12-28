package model

import "time"

// AgentCanvasMutation 状态常量。
const (
	CanvasMutationStatusApplied     = "applied"
	CanvasMutationStatusNotUndoable = "not_undoable"
	CanvasMutationStatusUndone      = "undone"
)

// AgentCanvasMutation 记录 Agent 单步画布写入的前后语义快照哈希与前像 JSON，
// 供 POST /api/v1/agent/runs/:id/undo 执行双哈希 CAS 精准单步撤销。
type AgentCanvasMutation struct {
	ID                 string    `gorm:"primaryKey;type:varchar(64)"`
	RunID              string    `gorm:"index:idx_agent_canvas_mutations_run_created,priority:1;type:varchar(64);not null"`
	ConversationID     string    `gorm:"index:idx_agent_canvas_mutations_conversation;type:varchar(64);not null"`
	UserID             string    `gorm:"index:idx_agent_canvas_mutations_user_canvas,priority:1;type:varchar(64);not null"`
	CanvasID           string    `gorm:"index:idx_agent_canvas_mutations_user_canvas,priority:2;type:varchar(64);not null"`
	StepID             string    `gorm:"type:varchar(128);not null"`
	ToolName           string    `gorm:"type:varchar(64);not null"`
	BeforeSnapshotHash string    `gorm:"type:varchar(64);not null"`
	AfterSnapshotHash  string    `gorm:"type:varchar(64);not null"`
	UndoneSnapshotHash string    `gorm:"type:varchar(64);not null;default:''"`
	BeforeSemanticJSON string    `gorm:"type:text;not null"`
	HasSubmittedTask   bool      `gorm:"not null;default:false"`
	Status             string    `gorm:"type:varchar(24);not null"`
	CreatedAt          time.Time `gorm:"index:idx_agent_canvas_mutations_run_created,priority:2;not null"`
	UndoneAt           *time.Time
}

// TableName 显式声明持久化表名，与 PostgreSQL 00001_init.sql 保持双向对齐。
func (AgentCanvasMutation) TableName() string { return "agent_canvas_mutations" }
