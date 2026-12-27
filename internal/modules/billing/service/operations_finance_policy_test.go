package service

import (
	"errors"
	"net/http"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
)

func TestP3_HB5_SaveCreditPolicyRequiresActorAndWritesAudit(t *testing.T) {
	db := testdb.OpenTestDB(t)

	// 空 actorID 必须 403 拒绝且不写审计。
	for _, empty := range []string{"", "   "} {
		_, err := SaveCreditPolicy(db, empty, billingdto.CreditPolicy{DefaultMultiplierBPS: 12000})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || kernel.StatusForReason(appErr.Reason) != http.StatusForbidden {
			t.Fatalf("empty actor %q must return 403 forbidden, got %v", empty, err)
		}
	}
	var count int64
	if err := db.Model(&audit.AdminAuditEvent{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rejected SaveCreditPolicy wrote audit row: count=%d", count)
	}

	// 合法 actorID 保存策略并同事务写管理员审计。
	saved, err := SaveCreditPolicy(db, "admin-finance-1", billingdto.CreditPolicy{
		DefaultMultiplierBPS: 15000,
		ModelMultiplierBPS:   map[string]int64{"gpt-4o": 20000},
	})
	if err != nil {
		t.Fatalf("SaveCreditPolicy failed: %v", err)
	}
	if saved.DefaultMultiplierBPS != 15000 || saved.ModelMultiplierBPS["gpt-4o"] != 20000 {
		t.Fatalf("unexpected saved credit policy: %#v", saved)
	}
	var ev audit.AdminAuditEvent
	if err := db.Where("actor_user_id = ? AND action = ?", "admin-finance-1", "billing.credit_policy.update").First(&ev).Error; err != nil {
		t.Fatalf("expected audit event for credit policy update: %v", err)
	}
	if ev.TargetType != "system_setting" || ev.TargetID != "credit_policy" {
		t.Fatalf("unexpected audit target: %#v", ev)
	}
}
