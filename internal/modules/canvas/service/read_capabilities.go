package service

import (
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"time"

	"gorm.io/gorm"
)

func ListStorageObjectReferences(store *gorm.DB, objectID string) ([]storagedto.StorageObjectRef, error) {
	return canvasrepository.NewStore(store).ListStorageObjectReferences(objectID)
}

func ActivityCounts(store *gorm.DB, ids []string, from, to time.Time, loc *time.Location) (map[string]int64, error) {
	return canvasrepository.NewStore(store).ActivityCounts(ids, from, to, loc)
}
