package model

import "time"

// MediaBatch 持久化一次批量并发媒体生成任务的权威状态。
// 独立建表既避免 agent_runs.state_json 膨胀，又支持 Recovery Worker 按 (phase, updated_at) 索引精准续跑。
type MediaBatch struct {
	ID              string     `json:"id" gorm:"primaryKey;size:64"`
	UserID          string     `json:"-" gorm:"size:80;not null"`
	ProjectID       string     `json:"projectId" gorm:"size:80;not null"`
	ConversationID  string     `json:"conversationId" gorm:"size:80;not null"`
	RunID           string     `json:"runId" gorm:"size:80;not null;index:idx_agent_media_batches_run_updated,priority:1"`
	CallID          string     `json:"callId" gorm:"size:190;not null"`
	ApprovalID      string     `json:"approvalId" gorm:"size:64;not null;default:'';index:idx_agent_media_batches_approval"`
	Mode            string     `json:"mode" gorm:"size:24;not null"`
	ModelName       string     `json:"modelName" gorm:"size:160;not null;default:''"`
	Phase           string     `json:"phase" gorm:"size:24;not null;index:idx_agent_media_batches_phase_updated,priority:1"`
	Concurrency     int        `json:"concurrency" gorm:"not null;default:3"`
	Canary          bool       `json:"canary" gorm:"not null;default:false"`
	MaxRetries      int        `json:"maxRetries" gorm:"not null;default:1"`
	CapMicrocredits int64      `json:"capMicrocredits" gorm:"not null;default:0"`
	TotalItems      int        `json:"totalItems" gorm:"not null;default:0"`
	ItemsJSON       string     `json:"-" gorm:"type:text;not null"`
	Revision        int64      `json:"revision" gorm:"not null;default:1"`
	LeaseOwner      string     `json:"-" gorm:"size:120;not null;default:''"`
	LeaseExpiresAt  *time.Time `json:"-"`
	CreatedAt       time.Time  `json:"createdAt" gorm:"not null"`
	UpdatedAt       time.Time  `json:"updatedAt" gorm:"not null;index:idx_agent_media_batches_run_updated,priority:2;index:idx_agent_media_batches_phase_updated,priority:2"`
}

func (MediaBatch) TableName() string { return "agent_media_batches" }
