package model

import (
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
)

// ResourceOffloadJob 记录对象存储写入失败、作品先落在本地的资源。
// Target* 冻结首次上传时的位置和对象键；本地原件与播放副本在 LocalDeleteAfter 之后清理。
type ResourceOffloadJob struct {
	ID                     string                           `json:"id" gorm:"primaryKey;size:64"`
	UserID                 string                           `json:"userId" gorm:"index;size:64"`
	ResourceID             string                           `json:"resourceId" gorm:"uniqueIndex;size:64"`
	TaskID                 string                           `json:"taskId" gorm:"index;size:64"`
	Size                   int64                            `json:"size"`
	LocalObjectKey         string                           `json:"localObjectKey"`
	OriginInstanceID       string                           `json:"originInstanceId" gorm:"size:128;not null;default:'';index:idx_resource_offload_jobs_origin,priority:2"`
	TargetProvider         string                           `json:"targetProvider" gorm:"size:64"`
	TargetEndpoint         string                           `json:"targetEndpoint"`
	TargetBucket           string                           `json:"targetBucket" gorm:"size:160"`
	TargetStorageSettingID string                           `json:"-" gorm:"size:64"`
	TargetObjectKey        string                           `json:"targetObjectKey"`
	Status                 storagedto.ResourceOffloadStatus `json:"status" gorm:"size:24;index:idx_resource_offload_jobs_due,priority:1;index:idx_resource_offload_jobs_origin,priority:1"`
	Attempts               int                              `json:"attempts"`
	LastErrorCode          string                           `json:"lastErrorCode" gorm:"size:80"`
	LastError              string                           `json:"lastError" gorm:"type:text"`
	NextAttemptAt          time.Time                        `json:"nextAttemptAt" gorm:"index:idx_resource_offload_jobs_due,priority:2;index:idx_resource_offload_jobs_origin,priority:3"`
	LeaseOwner             string                           `json:"-" gorm:"size:120"`
	LeaseExpiresAt         *time.Time                       `json:"-"`
	// 切换到对象存储时记下的本地播放副本，和原文件一起延迟清理。
	LocalPlaybackKey string     `json:"-"`
	LocalDeleteAfter *time.Time `json:"localDeleteAfter,omitempty" gorm:"index"`
	LocalDeletedAt   *time.Time `json:"localDeletedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// ResourceDeletionJob 是资源行硬删除与物理对象清理之间的持久交接。
// 存储字段在创建任务时冻结，因为同一事务会删掉 Resource 行。
type ResourceDeletionJob struct {
	ID               string                            `json:"id" gorm:"primaryKey;size:64"`
	UserID           string                            `json:"userId" gorm:"index;size:64"`
	ResourceID       string                            `json:"resourceId" gorm:"index;size:64"`
	Provider         string                            `json:"provider" gorm:"size:24"`
	Endpoint         string                            `json:"endpoint"`
	Bucket           string                            `json:"bucket" gorm:"size:160"`
	StorageSettingID string                            `json:"-" gorm:"index;size:64"`
	ObjectKey        string                            `json:"objectKey" gorm:"index"`
	Status           storagedto.ResourceDeletionStatus `json:"status" gorm:"index:idx_resource_deletion_jobs_due,priority:1;size:24"`
	Attempts         int                               `json:"attempts"`
	LastError        string                            `json:"lastError" gorm:"type:text"`
	NextAttemptAt    time.Time                         `json:"nextAttemptAt" gorm:"index:idx_resource_deletion_jobs_due,priority:2"`
	LeaseOwner       string                            `json:"-" gorm:"index;size:120"`
	LeaseExpiresAt   *time.Time                        `json:"-" gorm:"index"`
	CreatedAt        time.Time                         `json:"createdAt"`
	UpdatedAt        time.Time                         `json:"updatedAt"`
}

// Resource 服务端持久媒体真相源（影策同构）。
// 生成结果与上传素材先落成 resource:{id}，经 /api/resources/{id}/file 取回；
// 无对象存储时 provider=local，写入本机 data/resources。
type Resource struct {
	ID                string                    `json:"id" gorm:"primaryKey;size:64"`
	UserID            string                    `json:"userId" gorm:"size:64;index:idx_resources_user_created,priority:1;uniqueIndex:idx_resources_user_upload_key,priority:1"`
	Kind              string                    `json:"kind" gorm:"index;size:24"`
	Status            storagedto.ResourceStatus `json:"status" gorm:"index;size:24"`
	Provider          string                    `json:"provider" gorm:"size:24"`
	Endpoint          string                    `json:"endpoint"`
	Bucket            string                    `json:"bucket" gorm:"size:160"`
	StorageSettingID  string                    `json:"-" gorm:"index;size:64"`
	ObjectKey         string                    `json:"objectKey" gorm:"index"`
	MimeType          string                    `json:"mimeType" gorm:"size:120"`
	Size              int64                     `json:"size"`
	Width             int                       `json:"width"`
	Height            int                       `json:"height"`
	DurationMs        int64                     `json:"durationMs"`
	ETag              string                    `json:"etag" gorm:"size:160"`
	PlaybackStatus    string                    `json:"playbackStatus" gorm:"index;size:24"`
	PlaybackObjectKey string                    `json:"playbackObjectKey"`
	PlaybackError     string                    `json:"playbackError" gorm:"type:text"`
	ThumbnailStatus   string                    `json:"thumbnailStatus" gorm:"size:24"`
	ThumbnailMimeType string                    `json:"thumbnailMimeType" gorm:"size:120"`
	ThumbnailSize     int64                     `json:"thumbnailSize"`
	ThumbnailWidth    int                       `json:"thumbnailWidth"`
	ThumbnailHeight   int                       `json:"thumbnailHeight"`
	UploadKey         *string                   `json:"-" gorm:"size:64;uniqueIndex:idx_resources_user_upload_key,priority:2"`
	Error             string                    `json:"error"`
	CreatedAt         time.Time                 `json:"createdAt" gorm:"index:idx_resources_user_created,priority:2"`
	UpdatedAt         time.Time                 `json:"updatedAt"`
}
