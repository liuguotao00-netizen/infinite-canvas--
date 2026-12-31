package model

import "time"

// BridgeArtifact 存储配对设备间跨机文件/媒体中转元数据（对象实体经 storage 模块落盘并通过 resource_references 保护）。
type BridgeArtifact struct {
	ID             string     `gorm:"primaryKey;size:80" json:"id"`
	UserID         string     `gorm:"size:64;not null;index" json:"userId"`
	SourceDeviceID string     `gorm:"size:80;index" json:"sourceDeviceId,omitempty"`
	JobID          string     `gorm:"size:80;index" json:"jobId,omitempty"`
	Filename       string     `gorm:"size:200;not null" json:"filename"`
	MimeType       string     `gorm:"size:120" json:"mimeType,omitempty"`
	SizeBytes      int64      `gorm:"not null;default:0" json:"sizeBytes"`
	SHA256         string     `gorm:"column:sha256;size:64;index:idx_bridge_artifacts_sha256" json:"sha256,omitempty"`
	StorageKey     string     `gorm:"size:240;not null" json:"-"`
	ResourceID     string     `gorm:"size:80;index" json:"resourceId,omitempty"`
	Status         string     `gorm:"size:24;not null;index" json:"status"`
	UploadHash     string     `gorm:"size:64;index" json:"-"`
	UploadExpires  *time.Time `json:"-"`
	CompletedAt    *time.Time `json:"completedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

func (BridgeArtifact) TableName() string { return "bridge_artifacts" }
