package service

import (
	storagedto "mfncanvas/internal/modules/storage/dto"

	storagerepository "mfncanvas/internal/modules/storage/repository"

	"time"
)

// AdminStorageObjectItem 管理端存储资源列表项。
type AdminStorageObjectItem struct {
	ID         string    `json:"id"`
	ProviderID string    `json:"providerId"`
	Provider   string    `json:"provider"`
	Vendor     string    `json:"vendor"`
	Endpoint   string    `json:"endpoint"`
	Bucket     string    `json:"bucket"`
	ObjectKey  string    `json:"objectKey"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	FileURL    string    `json:"fileUrl"`
	MimeType   string    `json:"mimeType"`
	Bytes      int64     `json:"bytes"`
	Size       int64     `json:"size"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	DurationMs int64     `json:"durationMs"`
	CreatedBy  string    `json:"createdBy"`
	UserID     string    `json:"userId"`
	UserName   string    `json:"userName"`
	CreatedAt  time.Time `json:"createdAt"`
}

// AdminStorageObjectList 管理端存储资源分页结果。
type AdminStorageObjectList struct {
	Items []AdminStorageObjectItem `json:"items"`
	Total int64                    `json:"total"`
	Bytes int64                    `json:"bytes"`
}

// AdminStorageStats 管理端存储统计。
type AdminStorageStatsResult struct {
	ObjectCount   int64                                     `json:"objectCount"`
	ResourceCount int64                                     `json:"resourceCount"`
	ReadyCount    int64                                     `json:"readyCount"`
	Bytes         int64                                     `json:"bytes"`
	LogicalBytes  int64                                     `json:"logicalBytes"`
	PhysicalBytes int64                                     `json:"physicalBytes"`
	LocalBytes    int64                                     `json:"localBytes"`
	RemoteBytes   int64                                     `json:"remoteBytes"`
	ByKind        []storagerepository.ResourceKindStat      `json:"byKind"`
	ByProvider    []storagerepository.ResourceProviderStat  `json:"byProvider"`
	Offload       storagerepository.OffloadJobSummaryResult `json:"offload"`
}

// AdminDeleteStorageBlockedItem 无法删除的资源及引用原因。
type AdminDeleteStorageBlockedItem struct {
	ID         string                        `json:"id"`
	Reason     string                        `json:"reason"`
	References []storagedto.StorageObjectRef `json:"references"`
}

// AdminDeleteStorageResult 批量删除存储资源结果。
type AdminDeleteStorageResult struct {
	Deleted []string                        `json:"deleted"`
	Blocked []AdminDeleteStorageBlockedItem `json:"blocked"`
}
