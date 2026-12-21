package service

import (
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/observability"
)

func TestBillingReviewActionsRecordMetrics(t *testing.T) {
	store := database.OpenTestDB(t)
	metrics := observability.NewMetrics()
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}

	running := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-metric-run", ReservedAmountMicrocredits: 1000, RequestHash: "h-metric-run", TaskID: "task-metric-run",
	}, 2000)
	if err := MarkBillingRunning(store, running.ID, "up-metric"); err != nil {
		t.Fatal(err)
	}
	seedReviewTask(t, store, "task-metric-run", "u1", "running", running.ID)
	result, err := ReconcileBillingOrderWithQuerierMetrics(t.Context(), store, admin, running.ID, AdminReconcileBillingRequest{
		ReviewVersion: currentReviewVersion(t, store, running.ID), Note: "核查活动单",
	}, nil, testTaskSnapshots(), metrics)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "processing" {
		t.Fatalf("reconcile=%+v", result)
	}
	if got := metrics.SampleValue("billing_review_actions_total", map[string]string{"action": "reconcile", "outcome": "processing"}); got != 1 {
		t.Fatalf("reconcile metric=%v", got)
	}

	uncertain := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-metric-settle", ReservedAmountMicrocredits: 800, RequestHash: "h-metric-settle",
	}, 800)
	if err := MarkBillingUncertain(store, uncertain.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	if _, err := SettleUncertainBillingOrderWithMetrics(store, admin, uncertain.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, uncertain.ID), AmountMicrocredits: 800, Note: "人工结算",
	}, testTaskSnapshots(), metrics); err != nil {
		t.Fatal(err)
	}
	if got := metrics.SampleValue("billing_review_actions_total", map[string]string{"action": "settle", "outcome": "settled"}); got != 1 {
		t.Fatalf("settle metric=%v", got)
	}

	refundOrder := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-metric-refund", ReservedAmountMicrocredits: 500, RequestHash: "h-metric-refund",
	}, 500)
	if err := MarkBillingUncertain(store, refundOrder.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	if _, err := RefundUncertainBillingOrderWithMetrics(store, admin, refundOrder.ID, AdminRefundUncertainRequest{
		ReviewVersion: currentReviewVersion(t, store, refundOrder.ID), Note: "人工退款",
	}, testTaskSnapshots(), metrics); err != nil {
		t.Fatal(err)
	}
	if got := metrics.SampleValue("billing_review_actions_total", map[string]string{"action": "refund", "outcome": "refunded"}); got != 1 {
		t.Fatalf("refund metric=%v", got)
	}
	if _, err := RestoreRefundedBillingChargeWithMetrics(store, admin, refundOrder.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, refundOrder.ID), AmountMicrocredits: 500, Note: "补扣",
	}, testTaskSnapshots(), metrics); err != nil {
		t.Fatal(err)
	}
	if got := metrics.SampleValue("billing_review_actions_total", map[string]string{"action": "restore_charge", "outcome": "settled"}); got != 1 {
		t.Fatalf("restore charge metric=%v", got)
	}

	waiveOrder := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-metric-waive", ReservedAmountMicrocredits: 300, RequestHash: "h-metric-waive",
	}, 300)
	if err := finalizeOutcome(t, store, waiveOrder.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeFailed, Reason: "失败"}); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreRefundedBillingChargeWithMetrics(store, admin, waiveOrder.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, waiveOrder.ID), Action: "waive", Note: "免除补扣",
	}, testTaskSnapshots(), metrics); err != nil {
		t.Fatal(err)
	}
	if got := metrics.SampleValue("billing_review_actions_total", map[string]string{"action": "restore_waive", "outcome": "unchanged"}); got != 1 {
		t.Fatalf("restore waive metric=%v", got)
	}

	if _, err := SettleUncertainBillingOrderWithMetrics(store, usersdto.Actor{ID: "u1", Role: "user"}, uncertain.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: "v", AmountMicrocredits: 800, Note: "无权限",
	}, testTaskSnapshots(), metrics); err == nil {
		t.Fatal("non-admin settle must fail")
	}
	if got := metrics.SampleValue("billing_review_actions_total", map[string]string{"action": "settle", "outcome": "failed"}); got != 1 {
		t.Fatalf("failed settle metric=%v", got)
	}

	var missing *observability.Metrics
	if _, err := ReconcileBillingOrder(store, admin, running.ID, AdminReconcileBillingRequest{
		ReviewVersion: currentReviewVersion(t, store, running.ID), Note: "无 metrics 仍可核查",
	}, testTaskSnapshots()); err != nil {
		t.Fatal(err)
	}
	missing.IncBillingReviewAction("settle", "failed")
}
