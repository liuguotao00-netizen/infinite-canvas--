package model

import "time"

// ConversationDeletion 记录会话删除墓碑（状态仅 deleting / deleted），用于彻底禁止复用已删除的 conversation_id：
// 删除开始前先在事务内校验无未决支付并落 deleting 墓碑，取消并等待活跃 Run 退出后物理清理会话数据并将墓碑置为 deleted 永久保留；
// 任何后续 CreateRun / SaveProjectCheckpoint / SetPermission / SaveWork 等写入遇到处于 deleting 或 deleted 墓碑的 conversation_id
// 必须直接返回冲突拒绝复用，严禁触发清库或覆盖墓碑。
const (
	ConversationDeletionStateDeleting = "deleting"
	ConversationDeletionStateDeleted  = "deleted"
)

type ConversationDeletion struct {
	ID             string `json:"id" gorm:"primaryKey;size:64"`
	UserID         string `json:"-" gorm:"size:80;not null;uniqueIndex:ux_agent_conversation_deletions_scope,priority:1"`
	ProjectID      string `json:"projectId" gorm:"size:80;not null;uniqueIndex:ux_agent_conversation_deletions_scope,priority:2"`
	ConversationID string `json:"conversationId" gorm:"size:80;not null;uniqueIndex:ux_agent_conversation_deletions_scope,priority:3"`
	// State 仅允许 deleting（删除中）与 deleted（已删除墓碑）；唯一索引 ux_agent_conversation_deletions_scope 保障同一会话仅有一条墓碑。
	State          string     `json:"state" gorm:"size:24;not null"`
	ClaimOwner     string     `json:"-" gorm:"size:80;not null;default:''"`
	ClaimExpiresAt *time.Time `json:"-"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}
