package service

import (
	"time"

	storagerepository "mfncanvas/internal/modules/storage/repository"

	"gorm.io/gorm"
)

func ActivityCounts(store *gorm.DB, ids []string, from, to time.Time) (map[string]int64, error) {
	return storagerepository.NewStore(store).ActivityCounts(ids, from, to)
}
