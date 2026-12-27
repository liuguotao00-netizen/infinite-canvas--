package dto

import (
	"context"
	"time"
)

// EventMemoryUpdated 是长期记忆写入/待确认后写入 Run 事件流的稳定事件类型。
const EventMemoryUpdated = "memory_updated"

type MemoryEntryInput struct {
	ID      string `json:"id,omitempty"`
	Section string `json:"section"`
	Text    string `json:"text"`
}

type MemoryDocumentView struct {
	Entries      []AgentMemoryEntry `json:"entries"`
	Revision     int64              `json:"revision"`
	Hash         string             `json:"hash,omitempty"`
	CharCount    int                `json:"charCount"`
	Capacity     int                `json:"capacity"`
	Mode         string             `json:"mode"`
	PendingCount int64              `json:"pendingCount"`
	UpdatedAt    time.Time          `json:"updatedAt"`
}

type MemorySaveRequest struct {
	ExpectedRevision int64               `json:"expectedRevision"`
	Entries          *[]MemoryEntryInput `json:"entries"`
}

type MemorySettingsRequest struct {
	Mode string `json:"mode"`
}

type MemoryDecisionRequest struct {
	Decision string `json:"decision"`
}

type MemoryChangeView struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Section string `json:"section"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
}

type MemoryRevisionView struct {
	ID           string             `json:"id"`
	BaseRevision int64              `json:"baseRevision"`
	Revision     int64              `json:"revision"`
	Actor        string             `json:"actor"`
	RunID        string             `json:"runId,omitempty"`
	Status       string             `json:"status"`
	Summary      string             `json:"summary,omitempty"`
	Changes      []MemoryChangeView `json:"changes"`
	CreatedAt    time.Time          `json:"createdAt"`
	DecidedAt    *time.Time         `json:"decidedAt,omitempty"`
	RestoredAt   *time.Time         `json:"restoredAt,omitempty"`
	CanUndo      bool               `json:"canUndo"`
}

type MemoryRevisionListResponse struct {
	Revisions []MemoryRevisionView `json:"revisions"`
}

type MemoryUpdateOperation struct {
	Action  string `json:"action"`
	ID      string `json:"id,omitempty"`
	Section string `json:"section,omitempty"`
	Text    string `json:"text,omitempty"`
}

type MemoryUpdateInput struct {
	Operations []MemoryUpdateOperation `json:"operations"`
	Reason     string                  `json:"reason,omitempty"`
}

type MemoryUpdatedPayload struct {
	Status     string             `json:"status"`
	RevisionID string             `json:"revisionId,omitempty"`
	Summary    string             `json:"summary,omitempty"`
	Changes    []MemoryChangeView `json:"changes,omitempty"`
	CharCount  int                `json:"charCount,omitempty"`
	Capacity   int                `json:"capacity,omitempty"`
	Revision   int64              `json:"revision,omitempty"`
}

// MemoryToolContext 是运行期记忆工具所需的冻结上下文；不包含权限授权。
type MemoryToolContext struct {
	UserID      string
	RunID       string
	CallID      string
	MemoryMode  string
	ProfileJSON string
}

// MemoryToolPort 是工具注册表依赖的窄接口；由记忆应用子域实现，避免 tools 依赖 application。
type MemoryToolPort interface {
	SearchMemory(ctx context.Context, toolCtx MemoryToolContext, query string, limit int) (map[string]any, error)
	ReadProfile(ctx context.Context, toolCtx MemoryToolContext) (map[string]any, error)
}

type AgentProfileLayerView struct {
	Scope     string    `json:"scope"`
	CanvasID  string    `json:"canvasId,omitempty"`
	Content   string    `json:"content"`
	Revision  int64     `json:"revision"`
	Hash      string    `json:"hash,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

type AgentProfileView struct {
	Revision string                  `json:"revision"`
	Hash     string                  `json:"hash"`
	Layers   []AgentProfileLayerView `json:"layers"`
}

type AgentProfileUpdateRequest struct {
	Scope            string `json:"scope"`
	CanvasID         string `json:"canvasId,omitempty"`
	Content          string `json:"content"`
	ExpectedRevision int64  `json:"expectedRevision"`
}

type AdminMemoryDocumentView struct {
	UserID       string                  `json:"userId"`
	Mode         string                  `json:"mode"`
	Revision     int64                   `json:"revision"`
	CharCount    int                     `json:"charCount"`
	Capacity     int                     `json:"capacity"`
	Entries      []AgentMemoryEntry      `json:"entries"`
	Profiles     []AgentProfileLayerView `json:"profiles"`
	UpdatedAt    time.Time               `json:"updatedAt"`
	PendingCount int64                   `json:"pendingCount"`
}

// AdminMemoryDocumentListResponse 是管理端用户长期记忆列表的分页响应契约。
type AdminMemoryDocumentListResponse struct {
	Documents []AdminMemoryDocumentView `json:"documents"`
	Total     int64                     `json:"total"`
	Page      int                       `json:"page"`
	PageSize  int                       `json:"pageSize"`
}
