package repository

import (
	database "mfncanvas/internal/platform/database"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	"time"
)

func (store *Store) ActivityCounts(ids []string, from, to time.Time, channelID string) (map[string]int64, error) {
	db := store.DB()
	counts := map[string]int64{}
	type countRow struct {
		UserID string
		Total  int64
	}
	var textRows []countRow
	textQuery := database.CreatedRange(db.Model(&generationmodel.Task{}), "created_at", from, to).
		Select("user_id, COUNT(*) AS total").
		Where("user_id IN ? AND type = ?", ids, "canvas_text").
		Where("user_hidden_at IS NULL AND execution_kind <> ?", generationdto.ExecutionKindAgentDraft)
	if channelID != "" {
		// Agent 消息数同样受渠道筛选约束，渠道归并以路由尝试记录为准。
		textQuery = textQuery.Where("EXISTS (SELECT 1 FROM route_attempts ra WHERE ra.task_id = tasks.id AND ra.channel_id = ?)", channelID)
	}
	textQuery = textQuery.Group("user_id")
	if err := textQuery.Scan(&textRows).Error; err != nil {
		return nil, err
	}
	for _, row := range textRows {
		counts[row.UserID] = row.Total
	}
	return counts, nil
}
