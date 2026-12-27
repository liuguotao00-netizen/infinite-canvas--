package model

import "time"

// CanvasMediaVersion 是画布域持久化的媒体版本（按 owner+canvas+node 归属、版本号递增且不复用）。
// 版本记录完整媒体、生成配置快照、消费输入快照与执行回执；节点文档只保留当前选择与展示投影。
type CanvasMediaVersion struct {
	ID                string    `json:"id" gorm:"primaryKey;size:80"`
	OwnerKey          string    `json:"-" gorm:"column:owner_key;size:80;not null;uniqueIndex:ux_canvas_versions_dedup,priority:1;uniqueIndex:ux_canvas_versions_node_number,priority:1;index:idx_canvas_versions_owner_canvas_node,priority:1"`
	CanvasID          string    `json:"canvasId" gorm:"size:80;not null;uniqueIndex:ux_canvas_versions_dedup,priority:2;uniqueIndex:ux_canvas_versions_node_number,priority:2;index:idx_canvas_versions_owner_canvas_node,priority:2"`
	NodeID            string    `json:"nodeId" gorm:"size:160;not null;uniqueIndex:ux_canvas_versions_dedup,priority:3;uniqueIndex:ux_canvas_versions_node_number,priority:3;index:idx_canvas_versions_owner_canvas_node,priority:3"`
	VersionNumber     int       `json:"number" gorm:"not null;uniqueIndex:ux_canvas_versions_node_number,priority:4"`
	ParentVersionID   string    `json:"parentVersionId,omitempty" gorm:"size:80;index:idx_canvas_versions_parent"`
	Source            string    `json:"source" gorm:"size:24;not null"`
	DedupKey          string    `json:"-" gorm:"size:190;not null;uniqueIndex:ux_canvas_versions_dedup,priority:4"`
	MediaFingerprint  string    `json:"-" gorm:"size:64;not null"`
	MediaJSON         string    `json:"media" gorm:"type:text"`
	CandidatesJSON    string    `json:"-" gorm:"type:text"`
	GenerationJSON    string    `json:"-" gorm:"type:text"`
	InputSnapshotJSON string    `json:"-" gorm:"type:text"`
	ReceiptJSON       string    `json:"-" gorm:"type:text"`
	CreatedAt         time.Time `json:"createdAt" gorm:"index:idx_canvas_versions_owner_canvas_node,priority:4"`
}

func (CanvasMediaVersion) TableName() string { return "canvas_media_versions" }

// CanvasMediaVersionCounter 是节点版本号的单调递增发号器：删除最大值后仍继续递增，
// 保证同一节点版本号永不复用；登记版本时与版本行同事务更新。
type CanvasMediaVersionCounter struct {
	OwnerKey   string `gorm:"column:owner_key;size:80;not null;primaryKey"`
	CanvasID   string `gorm:"size:80;not null;primaryKey"`
	NodeID     string `gorm:"size:160;not null;primaryKey"`
	LastNumber int    `gorm:"not null"`
}

func (CanvasMediaVersionCounter) TableName() string { return "canvas_media_version_counters" }
