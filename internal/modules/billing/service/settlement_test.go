package service

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/database"
)

func TestSettlementEvidenceIsolationAndRollback(t *testing.T) {
	db := database.OpenTestDB(t)
	if err := db.Exec("CREATE TABLE settlement_evidence_logs (id TEXT PRIMARY KEY, user_id TEXT, billing_order_id TEXT, input_tokens INTEGER, usage_available INTEGER, status TEXT, created_at TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	order := billingdto.BillingOrder{ID: "evidence", UserID: "alice", BillingMode: billingdto.BillingModeToken}
	sources := SettlementSources{
		LatestUsage: func(tx *gorm.DB, orderID, userID string) (SettlementUsage, error) {
			var row struct {
				InputTokens    int64
				OutputTokens   int64
				CachedTokens   int64
				CacheWrite     int64
				UsageAvailable bool
				Status         string
			}
			err := tx.Table("settlement_evidence_logs").
				Select("input_tokens, 0 as output_tokens, 0 as cached_tokens, 0 as cache_write, usage_available, status").
				Where("billing_order_id = ? AND user_id = ? AND usage_available = ? AND status = ?", orderID, userID, true, "succeeded").
				Order("created_at desc, id desc").Take(&row).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return SettlementUsage{}, nil
			}
			if err != nil {
				return SettlementUsage{}, err
			}
			if row.OutputTokens <= 0 && row.InputTokens <= 0 {
				return SettlementUsage{}, nil
			}
			return SettlementUsage{InputTokens: row.InputTokens, OutputTokens: row.OutputTokens, CachedTokens: row.CachedTokens, CacheWriteTokens: row.CacheWrite, Available: true}, nil
		},
	}
	rollback := errors.New("abort")
	err := db.Transaction(func(tx *gorm.DB) error {
		for i, user := range []string{"alice", "bob"} {
			row := map[string]any{
				"id": user, "user_id": user, "billing_order_id": order.ID, "usage_available": true,
				"input_tokens": i + 1, "status": "succeeded", "created_at": time.Now().Add(time.Duration(i) * time.Hour).Format(time.RFC3339),
			}
			if err := tx.Table("settlement_evidence_logs").Create(row).Error; err != nil {
				return err
			}
		}
		evidence, err := sources.evidence(tx, &order)
		if err != nil {
			return err
		}
		if !evidence.Usage.Available || evidence.Usage.InputTokens != 1 {
			t.Errorf("unexpected usage %+v", evidence.Usage)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	evidence, err := sources.evidence(db, &order)
	if err != nil || evidence.Usage.Available {
		t.Fatalf("rollback usage=%+v err=%v", evidence.Usage, err)
	}
}
