package model

import "time"

// CanvasSnapshot 是整画布历史快照持久化模型（按 owner_key + canvas_id 归属，单画布最多保留 20 份）。
// 不计入用户前端可见的结构化存储配额，随画布物理硬删同事务级联清理。
type CanvasSnapshot struct {
	ID           string    `json:"id" gorm:"primaryKey;size:64;not null"`
	OwnerKey     string    `json:"ownerKey" gorm:"column:owner_key;size:128;not null;index:idx_canvas_snapshots_owner_canvas_created,priority:1"`
	CanvasID     string    `json:"canvasId" gorm:"column:canvas_id;size:64;not null;index:idx_canvas_snapshots_owner_canvas_created,priority:2"`
	Revision     int64     `json:"revision" gorm:"not null;default:0"`
	Reason       string    `json:"reason" gorm:"size:32;not null;default:'auto'"`
	Title        string    `json:"title" gorm:"size:255;not null;default:''"`
	NodeCount    int       `json:"nodeCount" gorm:"type:integer;not null;default:0"`
	PayloadJSON  string    `json:"payloadJson" gorm:"type:text;not null"`
	StorageBytes int64     `json:"storageBytes" gorm:"not null;default:0"`
	CreatedAt    time.Time `json:"createdAt" gorm:"not null;index:idx_canvas_snapshots_owner_canvas_created,priority:3,sort:desc"`
}

// TableName 显式声明持久化表名，保证与 00001_init.sql 及表归属校验一致。
func (CanvasSnapshot) TableName() string { return "canvas_snapshots" }
