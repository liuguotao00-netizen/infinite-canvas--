package repository

import (
	canvasmodel "mfncanvas/internal/modules/canvas/model"

	"strings"
	"time"
)

func (store *Store) ActivityCounts(ids []string, from, to time.Time, loc *time.Location) (map[string]int64, error) {
	db := store.DB()
	counts := map[string]int64{}
	var canvasRows []struct {
		UserID    string
		UpdatedAt string
	}
	if err := db.Model(&canvasmodel.CanvasProject{}).
		Select("owner_key AS user_id, updated_at").
		Where("owner_key IN ? AND deleted_at = ''", ids).
		Find(&canvasRows).Error; err != nil {
		return nil, err
	}
	canvasDays := map[string]map[string]bool{}
	for _, row := range canvasRows {
		parsed, ok := parseAnalyticsStoredTime(row.UpdatedAt)
		if !ok || parsed.Before(from) || (!to.IsZero() && !parsed.Before(to)) {
			continue
		}
		if canvasDays[row.UserID] == nil {
			canvasDays[row.UserID] = map[string]bool{}
		}
		canvasDays[row.UserID][parsed.In(loc).Format(time.DateOnly)] = true
	}
	for id, days := range canvasDays {
		counts[id] = int64(len(days))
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
