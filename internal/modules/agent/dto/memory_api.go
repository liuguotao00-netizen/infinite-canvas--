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
	RevisionID string             `json:"revisionId"`
	Summary    string             `json:"summary,omitempty"`
	Changes    []MemoryChangeView `json:"changes,omitempty"`
	CharCount  int                `json:"charCount,omitempty"`
	Capacity   int                `json:"capacity,omitempty"`
	Revision   int64              `json:"revision,omitempty"`
}

// MemoryToolContext 是运行期记忆工具所需的冻结上下文；不包含权限授权。
type MemoryToolContext struct {
	UserID      string
	CanvasID    string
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

// CanvasMemorySettingsView 是按画布粒度的记忆治理三开关视图。
type CanvasMemorySettingsView struct {
	CanvasID                 string    `json:"canvasId"`
	CandidateCardsEnabled    bool      `json:"candidateCardsEnabled"`
	CanvasProfileEnabled     bool      `json:"canvasProfileEnabled"`
	CrossCanvasRecallEnabled bool      `json:"crossCanvasRecallEnabled"`
	Revision                 int64     `json:"revision"`
	UpdatedAt                time.Time `json:"updatedAt,omitempty"`
}

// CanvasMemorySettingsPatchRequest 局部更新指定画布的记忆治理开关。
type CanvasMemorySettingsPatchRequest struct {
	CanvasID                 string `json:"canvasId"`
	CandidateCardsEnabled    *bool  `json:"candidateCardsEnabled,omitempty"`
	CanvasProfileEnabled     *bool  `json:"canvasProfileEnabled,omitempty"`
	CrossCanvasRecallEnabled *bool  `json:"crossCanvasRecallEnabled,omitempty"`
}

// MemoryCandidateView 是返回给前端「要记住这些吗」候选卡的单条候选契约。
type MemoryCandidateView struct {
	ID             string     `json:"id"`
	CanvasID       string     `json:"canvasId"`
	ConversationID string     `json:"conversationId,omitempty"`
	RunID          string     `json:"runId,omitempty"`
	Scope          string     `json:"scope"`
	Section        string     `json:"section"`
	Text           string     `json:"text"`
	Reason         string     `json:"reason,omitempty"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"createdAt"`
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
}

// MemoryCandidateListResponse 返回指定画布当前待确认的记忆候选列表。
type MemoryCandidateListResponse struct {
	CanvasID   string                `json:"canvasId"`
	Candidates []MemoryCandidateView `json:"candidates"`
}

// MemoryCandidateConfirmItem 描述用户勾选确认的单条候选及其最终目标作用域（允许用户临时切换 canvas / global）。
type MemoryCandidateConfirmItem struct {
	ID      string `json:"id"`
	Scope   string `json:"scope,omitempty"`
	Section string `json:"section,omitempty"`
}

// MemoryCandidateDecideRequest 批量确认勾选的记忆候选，或忽略指定候选。
type MemoryCandidateDecideRequest struct {
	CanvasID string                       `json:"canvasId"`
	Action   string                       `json:"action"` // confirm | dismiss
	Items    []MemoryCandidateConfirmItem `json:"items,omitempty"`
	IDs      []string                     `json:"ids,omitempty"`
}

// MemoryCandidateDecideResponse 返回确认/忽略后的最新剩余候选与写入摘要。
type MemoryCandidateDecideResponse struct {
	CanvasID        string                `json:"canvasId"`
	ConfirmedGlobal int                   `json:"confirmedGlobal"`
	ConfirmedCanvas int                   `json:"confirmedCanvas"`
	Dismissed       int                   `json:"dismissed"`
	Candidates      []MemoryCandidateView `json:"candidates"`
}

// MemoryCandidateDraft 是模型尾部协议提取出的单条原始候选草稿（供记忆子域过滤并暂存）。
type MemoryCandidateDraft struct {
	Text    string `json:"text"`
	Scope   string `json:"scope,omitempty"`
	Section string `json:"section,omitempty"`
	Reason  string `json:"reason,omitempty"`
}
