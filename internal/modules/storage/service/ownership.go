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
