package model

import "time"

type CanvasProject struct {
	// OwnerKey 是跨模块统一归属键（个人空间为用户 ID，团队预留 t:<teamID>），持久化列名 owner_key。
	OwnerKey              string `json:"ownerKey" gorm:"column:owner_key;primaryKey;size:80;index:idx_canvas_projects_owner_updated,priority:1;index:idx_canvas_projects_owner_title,priority:1;index:idx_canvas_projects_owner_nodes,priority:1"`
	ID                    string `json:"id" gorm:"primaryKey"`
	ProjectData           string `json:"projectData"`
	Title                 string `json:"title" gorm:"size:200;not null;default:'';index:idx_canvas_projects_owner_title,priority:2"`
	NodeCount             int    `json:"nodeCount" gorm:"type:integer;not null;default:0;index:idx_canvas_projects_owner_nodes,priority:2"`
	ThumbnailURL          string `json:"thumbnailUrl" gorm:"type:text;not null;default:''"`
	PreviewThumbnailsJSON string `json:"previewThumbnailsJson" gorm:"type:text;not null;default:'[]'"`
	Revision              int64  `json:"revision" gorm:"not null;default:1"`
	CreatedAt             string `json:"createdAt" gorm:"size:64"`
	UpdatedAt             string `json:"updatedAt" gorm:"index:idx_canvas_projects_owner_updated,priority:2"`
}

type CanvasEditProof struct {
	NodeID    string `json:"nodeId"`
	SessionID string `json:"sessionId"`
	Token     string `json:"token"`
}

// CanvasEditLease 节点级编辑租约：owner+canvas+node 唯一。
// 同节点标题、文本正文与提示词共享一份租约；纯移动、尺寸、连线与任务进度不受阻塞。
// Token 是持有者凭证，只在 acquire/renew 响应顶层返回，列表投影不暴露。
type CanvasEditLease struct {
	OwnerKey  string    `json:"-" gorm:"column:owner_key;primaryKey;size:80"`
	CanvasID  string    `json:"-" gorm:"primaryKey;size:80"`
	NodeID    string    `json:"nodeId" gorm:"primaryKey;size:160"`
	SessionID string    `json:"sessionId" gorm:"size:160"`
	Token     string    `json:"-" gorm:"size:80"`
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
