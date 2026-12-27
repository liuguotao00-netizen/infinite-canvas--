package model

// ConversationWork 一行只属于一个账号、项目、会话；版本比较防止跨标签重复回答。
type ConversationWork struct {
	UserID         string `gorm:"primaryKey;size:80"`
	ProjectID      string `gorm:"primaryKey;size:80"`
	ConversationID string `gorm:"primaryKey;size:80"`
	Version        int64  `gorm:"not null"`
	Payload        string `gorm:"type:text;not null"`
}

func (ConversationWork) TableName() string { return "agent_conversation_work" }
