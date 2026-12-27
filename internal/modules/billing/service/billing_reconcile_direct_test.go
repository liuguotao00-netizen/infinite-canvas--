package service

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
)

func TestDirectTextStepCrashReservedOrderReconcilesToUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := billingrepository.NewStore(store)
	if _, err := repo.AddPoolAvailable("u-direct", billingdto.CreditPoolGeneral, 100_000_000); err != nil {
		t.Fatalf("seed credits: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	staleTime := now.Add(-25 * time.Minute).Format(time.RFC3339)
	freshTime := now.Add(-5 * time.Minute).Format(time.RFC3339)

	reserveOrder := func(id, taskID, scene, status, updatedAt string) *billingdto.BillingOrder {
		t.Helper()
		order, err := repo.ReserveBillingOrder(&billingdto.BillingOrder{
			ID:                         id,
			UserID:                     "u-direct",
			IdempotencyKey:             "idem-" + id,
			RequestHash:                "hash-" + id,
			ModelKey:                   "gpt-5",
			ChannelID:                  "ch-1",
			TierID:                     "tier-1",
			Capability:                 "text",
			Pool:                       string(billingdto.CreditPoolGeneral),
			BillingMode:                billingdto.BillingModeToken,
			ReservedAmountMicrocredits: 2_000_000,
			AmountMicrocredits:         2_000_000,
			ChargeLimitSet:             true,
			ChargeLimitMicrocredits:    2_000_000,
			TaskID:                     taskID,
			Scene:                      scene,
			Status:                     billingdto.BillingStatusReserved,
		})
		if err != nil {
			t.Fatalf("reserve %s: %v", id, err)
		}
		if status == billingdto.BillingStatusRunning {
			if err := MarkBillingRunning(store, order.ID, ""); err != nil {
				t.Fatalf("mark running %s: %v", id, err)
			}
		}
		if err := store.Model(&billingmodel.BillingOrder{}).Where("id = ?", order.ID).Updates(map[string]any{
			"created_at": updatedAt,
			"updated_at": updatedAt,
		}).Error; err != nil {
			t.Fatalf("backdate %s: %v", id, err)
		}
		return order
	}

	staleReserved := reserveOrder("bo-direct-stale-res", "", billingdto.SceneAgentDirectText, billingdto.BillingStatusReserved, staleTime)
	staleRunning := reserveOrder("bo-direct-stale-run", "", billingdto.SceneAgentDirectText, billingdto.BillingStatusRunning, staleTime)
	freshReserved := reserveOrder("bo-direct-fresh-res", "", billingdto.SceneAgentDirectText, billingdto.BillingStatusReserved, freshTime)
	normalTaskOrder := reserveOrder("bo-task-stale-res", "task-normal-1", "create_task:canvas_text", billingdto.BillingStatusReserved, staleTime)

	// 直连订单 task_id="" 天然被 billing_auto_refund 排除，绝不会被自动退回。
	failedSubquery := store.Raw("SELECT 'task-normal-1' AS id")
	autoCandidates, err := repo.AutoRefundableBillingOrders(failedSubquery, 50, nil)
	if err != nil {
		t.Fatalf("AutoRefundableBillingOrders: %v", err)
	}
	for _, item := range autoCandidates {
		if item.ID == staleReserved.ID || item.ID == staleRunning.ID || item.ID == freshReserved.ID {
			t.Fatalf("direct text order %s must never be auto-refundable", item.ID)
		}
	}

	accountBefore, err := repo.GetOrCreateCreditAccount("u-direct")
	if err != nil {
		t.Fatalf("get account before: %v", err)
	}

	reconciled, err := ReconcileStaleDirectTextOrders(store, now, DefaultDirectTextStepReconcileTimeout, 100)
	if err != nil {
		t.Fatalf("ReconcileStaleDirectTextOrders: %v", err)
	}
	if reconciled != 2 {
		t.Fatalf("reconciled = %d, want 2", reconciled)
	}

	// 两条超时直连预占单（reserved / running）均通过 CAS 收敛为 uncertain，绝不自动退款。
	for _, id := range []string{staleReserved.ID, staleRunning.ID} {
		loaded, getErr := repo.GetBillingOrder(id)
		if getErr != nil || loaded == nil {
			t.Fatalf("load %s: %v", id, getErr)
		}
		if loaded.Status != billingdto.BillingStatusUncertain {
			t.Fatalf("order %s status = %q, want %q", id, loaded.Status, billingdto.BillingStatusUncertain)
		}
		if loaded.ErrorText != DirectTextStepStaleUncertainReason {
			t.Fatalf("order %s error_text = %q, want %q", id, loaded.ErrorText, DirectTextStepStaleUncertainReason)
		}
		if loaded.RefundedAmountMicrocredits != 0 {
			t.Fatalf("order %s must not refund, refunded = %d", id, loaded.RefundedAmountMicrocredits)
		}
	}

	// 算力账户可用与冻结余额保持不变（未静默退款）。
	accountAfter, err := repo.GetOrCreateCreditAccount("u-direct")
	if err != nil {
		t.Fatalf("get account after: %v", err)
	}
	if accountAfter.AvailableMicrocredits != accountBefore.AvailableMicrocredits ||
		accountAfter.ReservedMicrocredits != accountBefore.ReservedMicrocredits {
		t.Fatalf("account changed unexpectedly: before=%+v after=%+v", accountBefore, accountAfter)
	}

	// 未超时的直连单与关联 tasks 的普通订单均不受影响。
	freshLoaded, _ := repo.GetBillingOrder(freshReserved.ID)
	if freshLoaded.Status != billingdto.BillingStatusReserved {
		t.Fatalf("fresh direct order status = %q, want reserved", freshLoaded.Status)
	}
	normalLoaded, _ := repo.GetBillingOrder(normalTaskOrder.ID)
	if normalLoaded.Status != billingdto.BillingStatusReserved {
		t.Fatalf("normal task order status = %q, want reserved", normalLoaded.Status)
	}

	// 再次扫描幂等返回 0。
	second, err := ReconcileStaleDirectTextOrders(store, now, DefaultDirectTextStepReconcileTimeout, 100)
	if err != nil {
		t.Fatalf("second ReconcileStaleDirectTextOrders: %v", err)
	}
	if second != 0 {
		t.Fatalf("second reconciled = %d, want 0", second)
	}
}
