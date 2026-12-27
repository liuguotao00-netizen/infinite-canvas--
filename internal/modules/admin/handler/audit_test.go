package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	audit "mfncanvas/internal/platform/audit"
)

func TestAdminAuditEventsParsesMultiDimensionalQuery(t *testing.T) {
	var captured audit.ListQuery
	endpoints := Endpoints{
		AdminUseCases: AdminUseCases{
			ListAdminAuditEvents: func(_ context.Context, query audit.ListQuery) (audit.AdminAuditEventList, error) {
				captured = query
				return audit.AdminAuditEventList{
					Items: []audit.AdminAuditEvent{
						{
							ID:           "audit-1",
							ActorUserID:  "admin-1",
							Action:       "user.save",
							TargetType:   string(audit.TargetTypeUser),
							TargetID:     "u-42",
							Summary:      "保存用户",
							MetadataJSON: `{"before":{"status":"active"},"after":{"status":"ban"}}`,
							CreatedAt:    "2026-05-01T10:00:00Z",
						},
					},
					Total: 1,
				}, nil
			},
		},
	}

	req := httptest.NewRequest(
		http.MethodGet,
		"/api/admin/audit-events?startAt=2026-05-01T00%3A00%3A00Z&endAt=2026-05-02T23%3A59%3A59Z&action=user.save&targetType=user&actorUserId=admin-1&keyword=%E4%BF%9D%E5%AD%98&page=2&pageSize=50",
		nil,
	)
	rec := httptest.NewRecorder()
	endpoints.AdminAuditEvents(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if captured.StartAt != "2026-05-01T00:00:00Z" ||
		captured.EndAt != "2026-05-02T23:59:59Z" ||
		captured.Action != "user.save" ||
		captured.TargetType != "user" ||
		captured.ActorUserID != "admin-1" ||
		captured.Keyword != "保存" ||
		captured.Page != 2 ||
		captured.PageSize != 50 {
		t.Fatalf("unexpected captured query: %+v", captured)
	}

	var envelope struct {
		Code int                       `json:"code"`
		Data audit.AdminAuditEventList `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if envelope.Code != 0 || envelope.Data.Total != 1 || len(envelope.Data.Items) != 1 {
		t.Fatalf("unexpected response envelope: %+v", envelope)
	}
	if envelope.Data.Items[0].MetadataJSON != `{"before":{"status":"active"},"after":{"status":"ban"}}` {
		t.Fatalf("metadataJson missing or altered: %q", envelope.Data.Items[0].MetadataJSON)
	}
}
