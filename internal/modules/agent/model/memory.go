package model

import "time"

// AgentMemoryDocument 是长期记忆文档的持久化模型。
type AgentMemoryDocument struct {
	UserID       string    `json:"userId" gorm:"primaryKey;size:64"`
	EntriesJSON  string    `json:"-" gorm:"type:text"`
	NextEntrySeq int64     `json:"-" gorm:"not null;default:0"`
	Revision     int64     `json:"revision" gorm:"not null;default:1"`
	Hash         string    `json:"hash" gorm:"size:64"`
	CharCount    int       `json:"charCount" gorm:"not null;default:0"`
	Mode         string    `json:"mode" gorm:"size:16;not null;default:auto"`
	Capacity     int       `json:"capacity" gorm:"not null;default:5000"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// AgentMemoryRevision 是记忆变更的前后快照，支持幂等、待确认、撤销与审计。
type AgentMemoryRevision struct {
	ID           string     `json:"id" gorm:"primaryKey;size:64"`
	UserID       string     `json:"userId" gorm:"size:64;not null;index:idx_agent_memory_revisions_owner_created,priority:1"`
	BaseRevision int64      `json:"baseRevision" gorm:"not null;default:0"`
	Revision     int64      `json:"revision" gorm:"not null;default:0"`
	Actor        string     `json:"actor" gorm:"size:16;not null"`
	RunID        string     `json:"runId,omitempty" gorm:"size:64;index:idx_agent_memory_revisions_run_call,priority:1"`
	CallID       string     `json:"callId,omitempty" gorm:"size:128;index:idx_agent_memory_revisions_run_call,priority:2"`
	Status       string     `json:"status" gorm:"size:16;index;not null"`
	Summary      string     `json:"summary" gorm:"size:500"`
	OpsJSON      string     `json:"-" gorm:"type:text"`
	BeforeJSON   string     `json:"-" gorm:"type:text"`
	AfterJSON    string     `json:"-" gorm:"type:text"`
	ChangesJSON  string     `json:"-" gorm:"type:text"`
	CreatedAt    time.Time  `json:"createdAt" gorm:"index:idx_agent_memory_revisions_owner_created,priority:2"`
	DecidedAt    *time.Time `json:"decidedAt,omitempty"`
	RestoredAt   *time.Time `json:"restoredAt,omitempty"`
}

// AgentProfile 是分层长期偏好文档；当前作用域为 user / canvas。
type AgentProfile struct {
	ID        string    `json:"id" gorm:"primaryKey;size:64"`
	UserID    string    `json:"userId" gorm:"size:64;not null;uniqueIndex:ux_agent_profiles_owner_scope,priority:1"`
	Scope     string    `json:"scope" gorm:"size:16;not null;uniqueIndex:ux_agent_profiles_owner_scope,priority:2"`
	CanvasID  string    `json:"canvasId,omitempty" gorm:"size:80;not null;default:'';uniqueIndex:ux_agent_profiles_owner_scope,priority:3"`
	Content   string    `json:"content" gorm:"type:text"`
	Revision  int64     `json:"revision" gorm:"not null;default:1"`
	Hash      string    `json:"hash" gorm:"size:64"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AgentRunContext 保存单 Run 冻结的记忆/历史回忆/偏好快照。
type AgentRunContext struct {
	RunID          string    `json:"runId" gorm:"primaryKey;size:64"`
	MemoryMode     string    `json:"memoryMode" gorm:"size:16;not null;default:auto"`
	MemoryJSON     string    `json:"-" gorm:"type:text"`
	WorkRecallJSON string    `json:"-" gorm:"type:text"`
	ProfileJSON    string    `json:"-" gorm:"type:text"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// AgentCanvasMemorySettings 保存按画布粒度的记忆治理三开关配置。
type AgentCanvasMemorySettings struct {
	ID                       string    `json:"id" gorm:"primaryKey;size:64"`
	UserID                   string    `json:"userId" gorm:"size:64;not null;uniqueIndex:ux_agent_canvas_memory_settings_owner_canvas,priority:1"`
	CanvasID                 string    `json:"canvasId" gorm:"size:80;not null;uniqueIndex:ux_agent_canvas_memory_settings_owner_canvas,priority:2"`
	CandidateCardsEnabled    bool      `json:"candidateCardsEnabled" gorm:"not null;default:true"`
	CanvasProfileEnabled     bool      `json:"canvasProfileEnabled" gorm:"not null;default:true"`
	CrossCanvasRecallEnabled bool      `json:"crossCanvasRecallEnabled" gorm:"not null;default:true"`
	Revision                 int64     `json:"revision" gorm:"not null;default:1"`
	CreatedAt                time.Time `json:"createdAt"`
	UpdatedAt                time.Time `json:"updatedAt"`
}

// AgentMemoryCandidate 保存对话完成后提炼出的待用户勾选确认的记忆候选条目。
type AgentMemoryCandidate struct {
	ID             string     `json:"id" gorm:"primaryKey;size:64"`
	UserID         string     `json:"userId" gorm:"size:64;not null;index:idx_agent_memory_candidates_owner_canvas_status,priority:1;uniqueIndex:ux_agent_memory_candidates_pending_fp,priority:1,where:status = 'pending'"`
	CanvasID       string     `json:"canvasId" gorm:"size:80;not null;index:idx_agent_memory_candidates_owner_canvas_status,priority:2;uniqueIndex:ux_agent_memory_candidates_pending_fp,priority:2,where:status = 'pending'"`
	ConversationID string     `json:"conversationId" gorm:"size:80;not null;default:''"`
	RunID          string     `json:"runId" gorm:"size:64;not null;default:''"`
	Scope          string     `json:"scope" gorm:"size:16;not null;default:canvas"`
	Section        string     `json:"section" gorm:"size:16;not null;default:notes"`
	Text           string     `json:"text" gorm:"type:text;not null"`
	Fingerprint    string     `json:"fingerprint" gorm:"size:128;not null;uniqueIndex:ux_agent_memory_candidates_pending_fp,priority:3,where:status = 'pending'"`
	Reason         string     `json:"reason" gorm:"size:300;not null;default:''"`
	Status         string     `json:"status" gorm:"size:16;not null;default:pending;index:idx_agent_memory_candidates_owner_canvas_status,priority:3"`
	CreatedAt      time.Time  `json:"createdAt" gorm:"index:idx_agent_memory_candidates_owner_canvas_status,priority:4"`
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
}
