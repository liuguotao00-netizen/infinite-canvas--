package service

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	repository "mfncanvas/internal/modules/storage/repository"

	"gorm.io/gorm"
)

// ReadyResourceIDs 只暴露本人可用的资源标识，不泄漏存储位置。
func ReadyResourceIDs(tx *gorm.DB, userID string, ids []string) (map[string]struct{}, error) {
	items, err := repository.NewStore(tx).ResourcesForUserIDsTx(tx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.Status == storagedto.ResourceStatusReady {
			out[item.ID] = struct{}{}
		}
	}
	return out, nil
}

// ReadyResourcesForUserTx 在调用方事务内批量读取归属指定用户且已就绪的资源权威元数据（含时长、分辨率与存储位置）。
func ReadyResourcesForUserTx(tx *gorm.DB, userID string, ids []string) (map[string]storagedto.Resource, error) {
	items, err := repository.NewStore(tx).ResourcesForUserIDsTx(tx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]storagedto.Resource, len(items))
	for _, item := range items {
		if item.Status == storagedto.ResourceStatusReady && item.UserID == userID {
			out[item.ID] = item
		}
	}
	return out, nil
}
