package repository

import (
	storagemodel "mfncanvas/internal/modules/storage/model"

	"time"
)

func (store *Store) ActivityCounts(ids []string, from, to time.Time) (map[string]int64, error) {
	db := store.DB()
	counts := map[string]int64{}
	type countRow struct {
		UserID string
		Total  int64
	}
	var resourceRows []countRow
	if err := db.Model(&storagemodel.Resource{}).
		Select("user_id, COUNT(*) AS total").
		Where("user_id IN ? AND created_at >= ? AND created_at < ?", ids, from, to).
		Group("user_id").Scan(&resourceRows).Error; err != nil {
		return nil, err
	}
	for _, row := range resourceRows {
		counts[row.UserID] = row.Total
	}
	return counts, nil
}
