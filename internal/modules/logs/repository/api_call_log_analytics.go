package repository

import (
	logsdto "mfncanvas/internal/modules/logs/dto"

	"encoding/json"
	"strings"
	"time"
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

// APICallLogResourceReferences 查找被日志生成内容快照引用的资源。
func (store *Store) APICallLogResourceReferences(userID string, resourceIDs []string) ([]logsdto.ResourceReference, error) {
	if len(resourceIDs) == 0 {
		return []logsdto.ResourceReference{}, nil
	}
	valid := make([]string, 0, len(resourceIDs))
	for _, id := range resourceIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			valid = append(valid, trimmed)
		}
	}
	if len(valid) == 0 {
		return []logsdto.ResourceReference{}, nil
	}
	db := store.DB()
	query := db.Model(&logsdto.ApiCallLog{}).Select("id", "user_id", "task_id", "model", "path", "generation_content_json")
	if userID != "" {
		query = query.Where("user_id = ?", userID)
	}
	query = query.Where("generation_content_json LIKE ?", "%resourceId%").Order("created_at desc, id desc")
	refs := make([]logsdto.ResourceReference, 0)
	seen := map[string]bool{}
	page := 0
	const pageSize = 500
	for {
		var batch []logsdto.ApiCallLog
		if err := query.Offset(page * pageSize).Limit(pageSize).Find(&batch).Error; err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		for _, logItem := range batch {
			if !apiCallLogReferencesAny(logItem.GenerationContentJSON, valid) {
				continue
			}
			if seen[logItem.ID] {
				continue
			}
			seen[logItem.ID] = true
			title := "生成请求快照引用"
			if label := strings.TrimSpace(logItem.Model); label != "" {
				title = label + " · 生成请求快照引用"
			}
			refs = append(refs, logsdto.ResourceReference{Kind: "请求日志", ID: logItem.ID, Title: title})
		}
		if len(batch) < pageSize {
			break
		}
		page++
	}
	return refs, nil
}

func apiCallLogReferencesAny(raw string, resourceIDs []string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	var snapshot struct {
		References []struct {
			ResourceID string `json:"resourceId"`
		} `json:"references"`
	}
	if json.Unmarshal([]byte(raw), &snapshot) == nil && len(snapshot.References) > 0 {
		for _, ref := range snapshot.References {
			if ref.ResourceID == "" {
				continue
			}
			for _, resourceID := range resourceIDs {
				if ref.ResourceID == resourceID {
					return true
				}
			}
		}
		return false
	}
	for _, resourceID := range resourceIDs {
		if strings.Contains(raw, `"resourceId":"`+resourceID+`"`) {
			return true
		}
	}
	return false
}
