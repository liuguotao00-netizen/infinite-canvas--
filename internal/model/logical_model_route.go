package model

import "time"

// LogicalModelRevision 固化一次可发布的前台能力合同（影策硬切）。
type LogicalModelRevision struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:64"`
	LogicalModelID     string    `json:"logicalModelId" gorm:"size:64;index;uniqueIndex:idx_logical_revision_version,priority:1"`
	Version            int       `json:"version" gorm:"uniqueIndex:idx_logical_revision_version,priority:2"`
	CapabilitySpecJSON string    `json:"-" gorm:"type:text"`
	DefaultOptionsJSON string    `json:"-" gorm:"type:text"`
	CreatedBy          string    `json:"createdBy" gorm:"size:64;index"`
	CreatedAt          time.Time `json:"createdAt"`
}

// LogicalModelRoute 供应线路：revision → channel_model（影策硬切真相选路）。
type LogicalModelRoute struct {
	ID                     string    `json:"id" gorm:"primaryKey;size:64"`
	LogicalModelRevisionID string    `json:"logicalModelRevisionId" gorm:"size:64;index;uniqueIndex:idx_logical_route_member,priority:1"`
	ChannelModelID         string    `json:"channelModelId" gorm:"size:64;index;uniqueIndex:idx_logical_route_member,priority:2"`
	Enabled                bool      `json:"enabled" gorm:"index"`
	Priority               int       `json:"priority" gorm:"index"`
	Weight                 int       `json:"weight"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

// LogicalModelGraph 运行时选路所需的完整图。
type LogicalModelGraph struct {
	Model         LogicalModel
	Revision      LogicalModelRevision
	Routes        []LogicalModelRoute
	ChannelModels map[string]ChannelModel // id → row
}
