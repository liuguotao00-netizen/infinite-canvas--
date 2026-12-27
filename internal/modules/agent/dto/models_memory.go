package dto

import "time"

const (
	AgentMemoryModeAuto   = "auto"
	AgentMemoryModeReview = "review"
	AgentMemoryModeOff    = "off"

	AgentMemorySectionUser  = "user"
	AgentMemorySectionNotes = "notes"

	AgentMemoryRevisionApplied  = "applied"
	AgentMemoryRevisionPending  = "pending"
	AgentMemoryRevisionRejected = "rejected"

	AgentMemoryActorAgent   = "agent"
	AgentMemoryActorUser    = "user"
	AgentMemoryActorRestore = "restore"

	AgentProfileScopeUser   = "user"
	AgentProfileScopeCanvas = "canvas"
)

// AgentMemoryEntry 是长期记忆文件里的一条记录；ID 在本文件内单调递增且不复用。
type AgentMemoryEntry struct {
	ID          string    `json:"id"`
	Section     string    `json:"section"`
	Text        string    `json:"text"`
	Source      string    `json:"source,omitempty"`
	OriginRunID string    `json:"originRunId,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}
