package model

import "time"

type CanvasProject struct {
	// OwnerKey 是跨模块统一归属键（个人空间为用户 ID，团队预留 t:<teamID>），持久化列名 owner_key。
	OwnerKey    string `json:"ownerKey" gorm:"column:owner_key;primaryKey;size:80;index:idx_canvas_projects_owner_deleted_updated,priority:1"`
	ID          string `json:"id" gorm:"primaryKey"`
	ProjectData string `json:"projectData"`
	Revision    int64  `json:"revision" gorm:"not null;default:1"`
	CreatedAt   string `json:"createdAt" gorm:"size:64"`
	UpdatedAt   string `json:"updatedAt" gorm:"index:idx_canvas_projects_owner_deleted_updated,priority:3"`
	DeletedAt   string `json:"deletedAt" gorm:"not null;default:'';index:idx_canvas_projects_deleted_at;index:idx_canvas_projects_owner_deleted_updated,priority:2"`
}

type CanvasEditProof struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	Token     string `json:"token"`
	Field     string `json:"field,omitempty"`
}

// CanvasEditLease 节点级编辑租约，按 owner+canvas+node+field 分字段持有。
type CanvasEditLease struct {
	OwnerKey  string    `json:"-" gorm:"column:owner_key;primaryKey;size:80"`
	CanvasID  string    `json:"-" gorm:"primaryKey;size:80"`
	NodeID    string    `json:"nodeId" gorm:"primaryKey;size:160"`
	Field     string    `json:"field" gorm:"primaryKey;size:160;default:''"`
	SessionID string    `json:"sessionId" gorm:"size:160"`
	Token     string    `json:"token" gorm:"size:80"`
	ExpiresAt time.Time `json:"expiresAt" gorm:"index"`
}

// CanvasShare 画布公开分享。
type CanvasShare struct {
	ID          string     `json:"id" gorm:"primaryKey;size:64"`
	OwnerKey    string     `json:"ownerKey" gorm:"column:owner_key;size:80;uniqueIndex:idx_canvas_share_owner_project,priority:1"`
	ProjectID   string     `json:"projectId" gorm:"index;size:80;uniqueIndex:idx_canvas_share_owner_project,priority:2"`
	TokenHash   string     `json:"-" gorm:"uniqueIndex;size:64"`
	TokenCipher string     `json:"-" gorm:"type:text"`
	Enabled     bool       `json:"enabled" gorm:"index"`
	ExpiresAt   *time.Time `json:"expiresAt" gorm:"index"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// CanvasMutationReceipt 幂等回执，避免重复提交。
type CanvasMutationReceipt struct {
	ID            string    `json:"id" gorm:"primaryKey;size:80"`
	OwnerKey      string    `json:"ownerKey" gorm:"column:owner_key;size:80;uniqueIndex:idx_canvas_mutation_receipt_identity,priority:1"`
	CanvasID      string    `json:"canvasId" gorm:"index;size:80;uniqueIndex:idx_canvas_mutation_receipt_identity,priority:2"`
	MutationID    string    `json:"mutationId" gorm:"size:160;uniqueIndex:idx_canvas_mutation_receipt_identity,priority:3"`
	PayloadDigest string    `json:"payloadDigest" gorm:"size:64"`
	ResultJSON    string    `json:"resultJson" gorm:"type:text"`
	Revision      int64     `json:"revision"`
	CreatedAt     time.Time `json:"createdAt"`
}
