package dto

import "time"

// ResourceStatus 资源生命周期（影策同构）。
type ResourceStatus string

const (
	ResourceStatusPending ResourceStatus = "pending"
	ResourceStatusReady   ResourceStatus = "ready"
	ResourceStatusFailed  ResourceStatus = "failed"
	ResourceStatusDeleted ResourceStatus = "deleted"
)

// PlaybackStatus 本地视频兼容副本状态（影策同构）。
// 空串与 none 都表示无需转码，按原件播放。
const (
	PlaybackStatusNone       = "none"
	PlaybackStatusProcessing = "processing"
	PlaybackStatusReady      = "ready"
	PlaybackStatusFailed     = "failed"
)

// ThumbnailStatus 画布展示缩略图状态。对象键由原件 ObjectKey 派生，不单独持久化。
const (
	ThumbnailStatusNone   = "none"
	ThumbnailStatusReady  = "ready"
	ThumbnailStatusFailed = "failed"
)

// ResourceDeletionStatus 物理对象删除队列状态。资源行提交删除后由 worker 清理对象。
type ResourceDeletionStatus string

const (
	ResourceDeletionStatusPending    ResourceDeletionStatus = "pending"
	ResourceDeletionStatusProcessing ResourceDeletionStatus = "processing"
)

// ResourceOffloadStatus 本地兜底后补传到对象存储的任务状态。
type ResourceOffloadStatus string

const (
	ResourceOffloadPending    ResourceOffloadStatus = "pending"
	ResourceOffloadProcessing ResourceOffloadStatus = "processing"
	ResourceOffloadDone       ResourceOffloadStatus = "done"
	ResourceOffloadCancelled  ResourceOffloadStatus = "cancelled"
	ResourceOffloadFailed     ResourceOffloadStatus = "failed"
)

// ResourceOffloadJob 记录对象存储写入失败、作品先落在本地的资源。
// Target* 冻结首次上传时的位置和对象键；本地原件与播放副本在 LocalDeleteAfter 之后清理。
type ResourceOffloadJob struct {
	ID                     string                `json:"id"`
	UserID                 string                `json:"userId"`
	ResourceID             string                `json:"resourceId"`
	TaskID                 string                `json:"taskId"`
	Size                   int64                 `json:"size"`
	LocalObjectKey         string                `json:"localObjectKey"`
	OriginInstanceID       string                `json:"originInstanceId"`
	TargetProvider         string                `json:"targetProvider"`
	TargetEndpoint         string                `json:"targetEndpoint"`
	TargetBucket           string                `json:"targetBucket"`
	TargetStorageSettingID string                `json:"-"`
	TargetObjectKey        string                `json:"targetObjectKey"`
	Status                 ResourceOffloadStatus `json:"status"`
	Attempts               int                   `json:"attempts"`
	LastErrorCode          string                `json:"lastErrorCode"`
	LastError              string                `json:"lastError"`
	NextAttemptAt          time.Time             `json:"nextAttemptAt"`
	LeaseOwner             string                `json:"-"`
	LeaseExpiresAt         *time.Time            `json:"-"`
	// 切换到对象存储时记下的本地播放副本，和原文件一起延迟清理。
	LocalPlaybackKey string     `json:"-"`
	LocalDeleteAfter *time.Time `json:"localDeleteAfter,omitempty"`
	LocalDeletedAt   *time.Time `json:"localDeletedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// Resource 服务端持久媒体真相源（影策同构）。
// 生成结果与上传素材先落成 resource:{id}，经 /api/resources/{id}/file 取回；
// 无对象存储时 provider=local，写入本机 data/resources。
type Resource struct {
	ID                string         `json:"id"`
	UserID            string         `json:"userId"`
	Kind              string         `json:"kind"`
	Status            ResourceStatus `json:"status"`
	Provider          string         `json:"provider"`
	Endpoint          string         `json:"endpoint"`
	Bucket            string         `json:"bucket"`
	StorageSettingID  string         `json:"-"`
	ObjectKey         string         `json:"objectKey"`
	MimeType          string         `json:"mimeType"`
	Size              int64          `json:"size"`
	Width             int            `json:"width"`
	Height            int            `json:"height"`
	DurationMs        int64          `json:"durationMs"`
	ETag              string         `json:"etag"`
	PlaybackStatus    string         `json:"playbackStatus"`
	PlaybackObjectKey string         `json:"playbackObjectKey"`
	PlaybackError     string         `json:"playbackError"`
	ThumbnailStatus   string         `json:"thumbnailStatus"`
	ThumbnailMimeType string         `json:"thumbnailMimeType"`
	ThumbnailSize     int64          `json:"thumbnailSize"`
	ThumbnailWidth    int            `json:"thumbnailWidth"`
	ThumbnailHeight   int            `json:"thumbnailHeight"`
	UploadKey         *string        `json:"-"`
	Error             string         `json:"error"`
	CreatedAt         time.Time      `json:"createdAt"`
	UpdatedAt         time.Time      `json:"updatedAt"`
}
