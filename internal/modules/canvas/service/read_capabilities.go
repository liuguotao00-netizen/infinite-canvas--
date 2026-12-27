package service

import (
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	"time"

	"gorm.io/gorm"
)

func ActivityCounts(store *gorm.DB, ids []string, from, to time.Time, loc *time.Location) (map[string]int64, error) {
	return canvasrepository.NewStore(store).ActivityCounts(ids, from, to, loc)
}
