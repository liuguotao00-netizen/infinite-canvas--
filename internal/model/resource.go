package model

import "time"

// ResourceStatus 资源生命周期（影策同构）。
type ResourceStatus string

const (
	ResourceStatusPending ResourceStatus = "pending"
	ResourceStatusReady   ResourceStatus = "ready"
	ResourceStatusFailed  ResourceStatus = "failed"
	ResourceStatusDeleted ResourceStatus = "deleted"
)

// Resource 服务端持久媒体真相源（影策同构）。
// 生成结果与上传素材先落成 resource:{id}，经 /api/resources/{id}/file 取回；
// 无对象存储时 provider=local，写入本机 data/resources。
type Resource struct {
	ID               string         `json:"id" gorm:"primaryKey;size:36"`
	UserID           string         `json:"userId" gorm:"index;size:36;index:idx_resources_user_created,priority:1;uniqueIndex:idx_resources_user_upload_key,priority:1"`
	Kind             string         `json:"kind" gorm:"index;size:24"`
	Status           ResourceStatus `json:"status" gorm:"index;size:24"`
	Provider         string         `json:"provider" gorm:"size:24"`
	Endpoint         string         `json:"endpoint"`
	Bucket           string         `json:"bucket" gorm:"size:160"`
	StorageSettingID string         `json:"-" gorm:"index;size:36"`
	ObjectKey        string         `json:"objectKey" gorm:"index"`
	PublicURL        string         `json:"publicUrl"`
	MimeType         string         `json:"mimeType" gorm:"size:120"`
	Size             int64          `json:"size"`
	Width            int            `json:"width"`
	Height           int            `json:"height"`
	DurationMs       int64          `json:"durationMs"`
	ETag             string         `json:"etag" gorm:"size:160"`
	PlaybackStatus    string `json:"playbackStatus" gorm:"index;size:24"`
	PlaybackObjectKey string `json:"playbackObjectKey"`
	PlaybackError     string `json:"playbackError" gorm:"type:text"`
	ThumbnailStatus   string `json:"thumbnailStatus" gorm:"size:24"`
	ThumbnailMimeType string `json:"thumbnailMimeType" gorm:"size:120"`
	ThumbnailSize     int64  `json:"thumbnailSize"`
	ThumbnailWidth    int    `json:"thumbnailWidth"`
	ThumbnailHeight   int    `json:"thumbnailHeight"`
	UploadKey         *string   `json:"-" gorm:"size:64;uniqueIndex:idx_resources_user_upload_key,priority:2"`
	Error             string    `json:"error"`
	CreatedAt         time.Time `json:"createdAt" gorm:"index:idx_resources_user_created,priority:2"`
	UpdatedAt         time.Time `json:"updatedAt"`
}
