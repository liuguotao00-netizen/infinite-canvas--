package repository

import (
	"strings"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

func (store *Store) AnalyticsAPICallLogsPage(filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
	if limit <= 0 {
		return nil, nil
	}
	query, err := store.apiCallLogAnalyticsQuery(filter)
	if err != nil {
		return nil, err
	}
	if afterID != "" {
		query = query.Where("(api_call_logs.created_at > ? OR (api_call_logs.created_at = ? AND api_call_logs.id > ?))", afterCreatedAt, afterCreatedAt, afterID)
	}
	var logs []logsdto.CallMetric
	err = query.Select("id", "task_id", "request_kind", "channel_id", "model", "capability", "status", "status_code", "error_code", "error", "duration_ms", "input_tokens", "output_tokens", "cached_tokens", "usage_available", "media_count", "video_seconds", "billing_order_id", "user_id", "created_at").
		Order("api_call_logs.created_at asc, api_call_logs.id asc").
		Limit(limit).
		Find(&logs).Error
	for i := range logs {
		logs[i].KindLabel = logsdto.APICallRequestKindLabel(logs[i].RequestKind)
	}
	return logs, err
}

// APICallLogResourceReferences 通过结构化 resource_references 索引表查找被日志生成内容快照引用的资源，
// 替代对大 JSON 列的前导 % LIKE 与无限 OFFSET 全表扫描。
func (store *Store) APICallLogResourceReferences(userID string, resourceIDs []string) ([]logsdto.ResourceReference, error) {
	if len(resourceIDs) == 0 {
		return []logsdto.ResourceReference{}, nil
	}
	valid := make([]string, 0, len(resourceIDs))
	seenID := make(map[string]struct{}, len(resourceIDs))
	for _, id := range resourceIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, dup := seenID[trimmed]; dup {
			continue
		}
		seenID[trimmed] = struct{}{}
		valid = append(valid, trimmed)
	}
	if len(valid) == 0 {
		return []logsdto.ResourceReference{}, nil
	}
	type logRefRow struct {
		ID    string `gorm:"column:id"`
		Model string `gorm:"column:model"`
	}
	db := store.DB()
	query := db.Table("resource_references AS r").
		Select("DISTINCT l.id, l.model").
		Joins("JOIN api_call_logs AS l ON l.id = r.owner_id").
		Where("r.owner_type = ? AND r.resource_id IN ?", apiCallLogResourceRefOwnerType, valid)
	if trimmedUser := strings.TrimSpace(userID); trimmedUser != "" {
		query = query.Where("r.user_id = ?", trimmedUser)
	}
	var rows []logRefRow
	if err := query.Order("l.id desc").Limit(500).Scan(&rows).Error; err != nil {
		return nil, err
	}
	refs := make([]logsdto.ResourceReference, 0, len(rows))
	for _, row := range rows {
		title := "生成请求快照引用"
		if label := strings.TrimSpace(row.Model); label != "" {
			title = label + " · 生成请求快照引用"
		}
		refs = append(refs, logsdto.ResourceReference{Kind: "请求日志", ID: row.ID, Title: title})
	}
	return refs, nil
}
