package service

import (
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"

	"gorm.io/gorm"
)

func CleanupComfyBridgeRequests(store *gorm.DB, before, inspectBefore time.Time) error {
	return workflowsrepository.NewStore(store).CleanupComfyBridgeRequests(before, inspectBefore)
}

// ActiveComfyBridgeRequestTaskIDsSubquery 返回已登记 Comfy Bridge 请求的 task_id 有界只读投影。
// 语义与历史 NOT EXISTS 一致：只要存在请求行即排除，不按请求状态过滤。
func ActiveComfyBridgeRequestTaskIDsSubquery(db *gorm.DB) *gorm.DB {
	return workflowsrepository.ComfyBridgeRequestTaskIDs(db)
}

// ListStorageObjectReferences 只读扫描创作工作流对存储资源的引用。
func ListStorageObjectReferences(store *gorm.DB, objectID string) ([]storagedto.StorageObjectRef, error) {
	return workflowsrepository.NewStore(store).ListStorageObjectReferences(objectID)
}
