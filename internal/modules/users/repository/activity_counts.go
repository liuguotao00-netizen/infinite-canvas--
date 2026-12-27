package repository

import (
	usersmodel "mfncanvas/internal/modules/users/model"
	"strings"
	"time"
)

func (store *Store) ActivityCounts(ids []string, from, to time.Time) (map[string]int64, error) {
	db := store.DB()
	counts := map[string]int64{}
	var assetRows []struct {
		UserID    string
		CreatedAt string
	}
	if err := db.Model(&usersmodel.Asset{}).
		Select("user_id, created_at").
		Where("user_id IN ?", ids).
		Find(&assetRows).Error; err != nil {
		return nil, err
	}

	for _, row := range assetRows {
		parsed, ok := parseAnalyticsStoredTime(row.CreatedAt)
		if ok && (parsed.Before(from) || (!to.IsZero() && !parsed.Before(to))) {
			continue
		}
		counts[row.UserID]++
	}

	return counts, nil
}
func parseAnalyticsStoredTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}
