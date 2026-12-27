package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	database "mfncanvas/internal/platform/database"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"

	"gorm.io/gorm"
)

// analyticsTasksQuery 构造任务分析筛选查询；渠道条件通过 route_attempts 归属，
// 确保按渠道筛选时与日志口径一致，且分页查询共享同一套条件。
func (store *Store) analyticsTasksQuery(filter logsdto.AnalyticsFilter) (*gorm.DB, error) {
	db := store.DB()
	query := database.CreatedRange(db.Model(&generationmodel.Task{}), "created_at", filter.From, filter.To).
		Where("execution_kind <> ?", generationdto.ExecutionKindAgentDraft).
		Where("user_hidden_at IS NULL")
	if filter.UserID != "" {
		query = query.Where("user_id = ?", filter.UserID)
	}
	if filter.Model != "" {
		query = query.Where("model = ?", filter.Model)
	}
	if filter.ChannelID != "" {
		query = query.Where("EXISTS (SELECT 1 FROM route_attempts ra WHERE ra.task_id = tasks.id AND ra.channel_id = ?)", filter.ChannelID)
	}
	if filter.Capability != "" {
		query = query.Where("type LIKE ?", "%"+filter.Capability+"%")
	}
	return query, nil
}

// AnalyticsTasksPage 按 (created_at,id) keyset 稳定分页读取轻量任务列，供运营总览流式聚合使用。
func (store *Store) AnalyticsTasksPage(filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]generationdto.TaskMetric, error) {
	if limit <= 0 {
		return nil, nil
	}
	query, err := store.analyticsTasksQuery(filter)
	if err != nil {
		return nil, err
	}
	if afterID != "" {
		query = query.Where("(created_at > ? OR (created_at = ? AND id > ?))", afterCreatedAt, afterCreatedAt, afterID)
	}
	var tasks []generationdto.TaskMetric
	err = query.Select("id", "user_id", "type", "status", "model", "created_at").
		Order("created_at asc, id asc").
		Limit(limit).
		Find(&tasks).Error
	return tasks, err
}
