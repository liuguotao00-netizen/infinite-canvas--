package audit

import (
	"testing"

	"mfncanvas/internal/testutil/testdb"
)

func TestListAdminAuditEventsSupportsTimezoneDayBounds(t *testing.T) {
	db := testdb.OpenTestDB(t)
	// 2026-05-01T17:00:00Z 在 Asia/Shanghai (UTC+8) 属于 2026-05-02 01:00:00。
	if err := db.Create(&AdminAuditEvent{
		ID:          "audit-tz-1",
		ActorUserID: "admin-1",
		Action:      "user.save",
		TargetType:  string(TargetTypeUser),
		TargetID:    "u1",
		Summary:     "tz-check",
		CreatedAt:   "2026-05-01T17:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}

	utcRes, err := ListAdminAuditEvents(db, ListQuery{StartAt: "2026-05-02", EndAt: "2026-05-02"})
	if err != nil {
		t.Fatal(err)
	}
	if utcRes.Total != 0 {
		t.Fatalf("UTC 2026-05-02 should exclude 2026-05-01T17:00:00Z, got %d", utcRes.Total)
	}

	shRes, err := ListAdminAuditEvents(db, ListQuery{StartAt: "2026-05-02", EndAt: "2026-05-02", TZ: "Asia/Shanghai"})
	if err != nil {
		t.Fatal(err)
	}
	if shRes.Total != 1 || shRes.Items[0].ID != "audit-tz-1" {
		t.Fatalf("Asia/Shanghai 2026-05-02 should include 2026-05-01T17:00:00Z, got %+v", shRes)
	}

	if _, err := ListAdminAuditEvents(db, ListQuery{StartAt: "2026-05-02", TZ: "Invalid/Zone"}); err == nil {
		t.Fatal("invalid tz must be rejected")
	}
}
