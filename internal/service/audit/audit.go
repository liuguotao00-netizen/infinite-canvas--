package audit

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func newID(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func AppendAdminAudit(actorUserID, action, targetType, targetID, summary string, metadata map[string]any) error {
	raw, _ := json.Marshal(metadata)
	event := &model.AdminAuditEvent{
		ID:           newID("audit"),
		ActorUserID:  actorUserID,
		Action:       action,
		TargetType:   targetType,
		TargetID:     targetID,
		Summary:      truncateRunes(summary, 500),
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	return repository.CreateAdminAuditEvent(event)
}

// AdminAuditEventList 管理端审计事件分页结果。
type AdminAuditEventList struct {
	Items []model.AdminAuditEvent `json:"items"`
	Total int64                   `json:"total"`
}

func ListAdminAuditEvents(query model.Query) (AdminAuditEventList, error) {
	items, total, err := repository.ListAdminAuditEvents(query)
	if err != nil {
		return AdminAuditEventList{}, err
	}
	return AdminAuditEventList{Items: items, Total: total}, nil
}
