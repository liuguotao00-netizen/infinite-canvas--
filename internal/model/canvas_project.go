package model

import "time"

type CanvasProject struct {
	UserID      string `json:"userId" gorm:"primaryKey;index:idx_canvas_projects_user_deleted_updated,priority:1"`
	ID          string `json:"id" gorm:"primaryKey"`
	ProjectData string `json:"projectData"`
	Revision    int64  `json:"revision" gorm:"not null;default:1"`
	CreatedAt   string `json:"createdAt" gorm:"size:64"`
	UpdatedAt   string `json:"updatedAt" gorm:"index:idx_canvas_projects_user_deleted_updated,priority:3"`
	DeletedAt   string `json:"deletedAt" gorm:"not null;default:'';index:idx_canvas_projects_deleted_at;index:idx_canvas_projects_user_deleted_updated,priority:2"`
}

// CanvasEditLease 节点级编辑租约（影策同构精简版）。
type CanvasEditLease struct {
	UserID    string    `json:"-" gorm:"primaryKey;size:36"`
	CanvasID  string    `json:"-" gorm:"primaryKey;size:80"`
	NodeID    string    `json:"nodeId" gorm:"primaryKey;size:160"`
	SessionID string    `json:"sessionId" gorm:"size:160"`
	Token     string    `json:"token" gorm:"size:80"`
	ExpiresAt time.Time `json:"expiresAt" gorm:"index"`
}

// CanvasMutationReceipt 幂等回执，避免重复提交。
type CanvasMutationReceipt struct {
	ID            string    `json:"id" gorm:"primaryKey;size:80"`
	UserID        string    `json:"userId" gorm:"index;size:36;uniqueIndex:idx_canvas_mutation_receipt_identity,priority:1"`
	CanvasID      string    `json:"canvasId" gorm:"index;size:80;uniqueIndex:idx_canvas_mutation_receipt_identity,priority:2"`
	MutationID    string    `json:"mutationId" gorm:"size:160;uniqueIndex:idx_canvas_mutation_receipt_identity,priority:3"`
	PayloadDigest string    `json:"payloadDigest" gorm:"size:64"`
	ResultJSON    string    `json:"resultJson" gorm:"type:text"`
	Revision      int64     `json:"revision"`
	CreatedAt     time.Time `json:"createdAt"`
}
