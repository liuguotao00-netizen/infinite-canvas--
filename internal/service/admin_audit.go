package service

import (
	"encoding/json"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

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

func ListAdminAuditEvents(query model.Query) (map[string]any, error) {
	items, total, err := repository.ListAdminAuditEvents(query)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items, "total": total}, nil
}
