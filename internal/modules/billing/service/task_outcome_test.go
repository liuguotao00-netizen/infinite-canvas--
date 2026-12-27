package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

func seedBillingOrder(t *testing.T, store *gorm.DB, order billingdto.BillingOrder, credits int64) *billingdto.BillingOrder {
	t.Helper()
	if credits > 0 {
		if _, err := billingrepository.NewStore(store).AddPoolAvailable(order.UserID, billingdto.CreditPoolGeneral, credits); err != nil {
			t.Fatalf("seed credits: %v", err)
		}
	}
	if order.ID == "" {
		order.ID = "bo-test-" + order.IdempotencyKey
	}
	if order.ModelKey == "" {
		order.ModelKey = "model-test"
	}
	if order.MultiplierBasisPoints == 0 {
		order.MultiplierBasisPoints = 10_000
	}
	if order.BillingMode == "" {
		order.BillingMode = billingdto.BillingModeFixedRequest
	}
	if order.Status == "" {
		order.Status = billingdto.BillingStatusReserved
	}
	if order.BillingAccountID == "" {
		order.BillingAccountID = billingdto.PersonalAccountID(order.UserID)
	}
	saved, err := billingrepository.NewStore(store).ReserveBillingOrder(&order)
	if err != nil {
		t.Fatalf("reserve order: %v", err)
	}
	return saved
}

func finalizeOutcome(t *testing.T, store *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
	t.Helper()
	return store.Transaction(func(tx *gorm.DB) error {
		return (SettlementSources{}).FinalizeTaskOutcomeInTx(tx, orderID, outcome)
	})
}

func currentReviewVersion(t *testing.T, store *gorm.DB, orderID string) string {
	t.Helper()
	order, err := billingrepository.NewStore(store).GetBillingOrder(orderID)
	if err != nil || order == nil {
		t.Fatalf("load order %s: %v", orderID, err)
	}
	task, err := testTaskSnapshots().Get(store, order.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	return decideBillingReview(order, task).ReviewVersion
}

func orderAccount(t *testing.T, store *gorm.DB, userID string) *billingdto.CreditAccount {
	t.Helper()
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(userID)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestFinalizeTaskOutcomeSucceededSettlesOnce(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-settle", ReservedAmountMicrocredits: 1000, RequestHash: "h1",
	}, 2000)
	outcome := billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeSucceeded, ProviderRequestID: "up-1", Evidence: billingdto.SettlementEvidence{Delivered: true}}
	if err := finalizeOutcome(t, store, order.ID, outcome); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 1000 {
		t.Fatalf("stored = %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 1000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account = %+v", account)
	}
	if err := finalizeOutcome(t, store, order.ID, outcome); err != nil {
		t.Fatalf("replay: %v", err)
	}
	account = orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 1000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("replay changed account = %+v", account)
	}
}

func TestFinalizeTaskOutcomeBusinessFailureMarksUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-audio", Capability: "audio", BillingMode: billingdto.BillingModePerSecond,
		UnitPriceMicrocredits: 500, ReservedAmountMicrocredits: 2000, RequestHash: "h2",
	}, 2000)
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
		Status:   billingdto.TaskOutcomeSucceeded,
		Evidence: billingdto.SettlementEvidence{Capability: "audio", AudioEvidenceSource: billingdto.AudioEvidenceUnavailable},
	}); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusUncertain || stored.ErrorText == "" {
		t.Fatalf("stored = %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.ReservedMicrocredits != 2000 {
		t.Fatalf("uncertain must keep reservation, account=%+v", account)
	}
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
		Status:   billingdto.TaskOutcomeSucceeded,
		Evidence: billingdto.SettlementEvidence{AudioDurationMs: 3000, Capability: "audio"},
	}); err != nil {
		t.Fatalf("replay uncertain: %v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("uncertain auto retried: %+v", stored)
	}
}

func TestFinalizeTaskOutcomeAudioDurationSettlesBySeconds(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-audio-ok", Capability: "audio", BillingMode: billingdto.BillingModePerSecond,
		UnitPriceMicrocredits: 500_000, ReservedAmountMicrocredits: 2_000_000, RequestHash: "h3",
	}, 3_000_000)
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
		Status:   billingdto.TaskOutcomeSucceeded,
		Evidence: billingdto.SettlementEvidence{AudioDurationMs: 2500, AudioEvidenceSource: billingdto.AudioEvidenceFFmpeg, Capability: "audio", Delivered: true},
	}); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.Quantity != 3 || stored.ActualAmountMicrocredits != 1_500_000 || stored.RefundedAmountMicrocredits != 500_000 {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestFinalizeTaskOutcomeFailureRefundVsReview(t *testing.T) {
	store := testdb.OpenTestDB(t)
	refundable := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-fail-refund", ReservedAmountMicrocredits: 1000, RequestHash: "h4",
	}, 2000)
	if err := finalizeOutcome(t, store, refundable.ID, billingdto.TaskSettlementOutcome{
		Status: billingdto.TaskOutcomeFailed, Reason: "上游明确失败",
		Evidence: billingdto.SettlementEvidence{SubmissionOutcome: billingdto.SubmissionOutcomeNotSubmitted, UpstreamFailed: true},
	}); err != nil {
		t.Fatalf("finalize refund: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(refundable.ID)
	if stored.Status != billingdto.BillingStatusRefunded || stored.RefundedAmountMicrocredits != 1000 {
		t.Fatalf("refund stored = %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 2000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("refund account = %+v", account)
	}

	review := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-fail-review", ReservedAmountMicrocredits: 1000, RequestHash: "h5",
	}, 0)
	if err := finalizeOutcome(t, store, review.ID, billingdto.TaskSettlementOutcome{
		Status: billingdto.TaskOutcomeFailed, Reason: "结果保存失败", Review: true,
		Evidence: billingdto.SettlementEvidence{SubmissionOutcome: billingdto.SubmissionOutcomeAccepted, UpstreamSucceeded: true, ResultPersistenceFailed: true},
	}); err != nil {
		t.Fatalf("finalize review: %v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(review.ID)
	if stored.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("review stored = %+v", stored)
	}
	late := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-late", ReservedAmountMicrocredits: 500, RequestHash: "h6",
	}, 2000)
	if err := finalizeOutcome(t, store, late.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeFailed, Reason: "失败"}); err != nil {
		t.Fatal(err)
	}
	if err := finalizeOutcome(t, store, late.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeSucceeded}); err != nil {
		t.Fatal(err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(late.ID)
	if stored.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("late success auto charged: %+v", stored)
	}
}

func TestFinalizeTaskOutcomeConcurrentOnlyOneSettlement(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-race", ReservedAmountMicrocredits: 1000, RequestHash: "h7",
	}, 2000)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs[index] = finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeSucceeded, Evidence: billingdto.SettlementEvidence{Delivered: true}})
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent finalize error: %v", err)
		}
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 1000 {
		t.Fatalf("stored = %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 1000 {
		t.Fatalf("concurrent settle double charged: %+v", account)
	}
}

func TestRestoreRefundedBillingOrderCASAndBalance(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-restore", ReservedAmountMicrocredits: 1000, RequestHash: "h8",
	}, 1500)
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeFailed, Reason: "先退款"}); err != nil {
		t.Fatal(err)
	}
	if account := orderAccount(t, store, "u1"); account.AvailableMicrocredits != 1500 || account.ReservedMicrocredits != 0 {
		t.Fatalf("after refund=%+v", account)
	}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	if _, err := RestoreRefundedBillingCharge(store, admin, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, order.ID), AmountMicrocredits: 1000, Note: "管理员显式补扣"}, testTaskSnapshots()); err != nil {
		t.Fatalf("admin restore: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 1000 || stored.RefundedAmountMicrocredits != 0 {
		t.Fatalf("restored stored = %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 500 || account.ReservedMicrocredits != 0 {
		t.Fatalf("restored account = %+v", account)
	}
	var consumeCount int64
	if err := store.Table("credit_ledger_entries").Where("billing_order_id = ? AND type = ?", order.ID, billingdto.CreditLedgerConsume).Count(&consumeCount).Error; err != nil || consumeCount != 1 {
		t.Fatalf("consume ledger count=%d err=%v", consumeCount, err)
	}
}

func TestReserveBillingIdempotencyUserKeyAndHash(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := billingrepository.NewStore(store)
	for _, user := range []string{"u1", "u2"} {
		if _, err := repo.AddPoolAvailable(user, billingdto.CreditPoolGeneral, 5000); err != nil {
			t.Fatal(err)
		}
	}
	first, err := repo.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "shared-key", RequestHash: "hash-a",
		ReservedAmountMicrocredits: 1000, BillingAccountID: billingdto.PersonalAccountID("u1"),
	})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := repo.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "shared-key", RequestHash: "hash-a",
		ReservedAmountMicrocredits: 1000, BillingAccountID: billingdto.PersonalAccountID("u1"),
	})
	if err != nil || replay.ID != first.ID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	_, err = repo.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "shared-key", RequestHash: "hash-b",
		ReservedAmountMicrocredits: 1000, BillingAccountID: billingdto.PersonalAccountID("u1"),
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonIdempotencyKeyConflict || appErr.Status != kernel.CodeConflict {
		t.Fatalf("hash conflict err=%v", err)
	}
	other, err := repo.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: "u2", IdempotencyKey: "shared-key", RequestHash: "hash-a",
		ReservedAmountMicrocredits: 700, BillingAccountID: billingdto.PersonalAccountID("u2"),
	})
	if err != nil || other.ID == first.ID || other.UserID != "u2" {
		t.Fatalf("different user must not reuse order: other=%+v err=%v", other, err)
	}
}

func TestManualReviewSettlementRefundRestore(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := billingrepository.NewStore(store)
	makeUncertain := func(key string, mode string, reserved, unit int64) *billingdto.BillingOrder {
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u1", IdempotencyKey: key, BillingMode: mode, Capability: "audio",
			ReservedAmountMicrocredits: reserved, UnitPriceMicrocredits: unit, RequestHash: key,
		}, reserved)
		if err := MarkBillingRunning(store, order.ID, ""); err != nil {
			t.Fatal(err)
		}
		if err := MarkBillingUncertain(store, order.ID, "待核对"); err != nil {
			t.Fatal(err)
		}
		return order
	}
	order := makeUncertain("k-manual", billingdto.BillingModePerSecond, 2000, 500)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	user := usersdto.Actor{ID: "u1", Role: "user"}

	version := currentReviewVersion(t, store, order.ID)
	if _, err := SettleUncertainBillingOrder(store, user, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: version, AmountMicrocredits: 800, Note: "ok"}, testTaskSnapshots()); err == nil {
		t.Fatal("non-admin must be rejected")
	}
	if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: version, Note: "无证据"}, testTaskSnapshots()); err == nil {
		t.Fatal("missing evidence must be rejected")
	}
	if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: version, AmountMicrocredits: 5000, Note: "超过预授权"}, testTaskSnapshots()); err == nil {
		t.Fatal("amount over reservation must be rejected")
	}
	if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: version, DurationMs: 2500, Note: "实测时长核对"}, testTaskSnapshots()); err != nil {
		t.Fatalf("settle uncertain: %v", err)
	}
	stored, _ := repo.GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 1500 || stored.ResolvedBy != "admin-1" || stored.ResolutionNote == "" {
		t.Fatalf("settled order=%+v", stored)
	}
	if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, order.ID), DurationMs: 2500, Note: "重复"}, testTaskSnapshots()); err == nil {
		t.Fatal("duplicate settle must conflict")
	}

	refundOrder := makeUncertain("k-manual-refund", billingdto.BillingModeFixedRequest, 1000, 0)
	if _, err := RefundUncertainBillingOrder(store, admin, refundOrder.ID, AdminRefundUncertainRequest{ReviewVersion: currentReviewVersion(t, store, refundOrder.ID), Note: "人工确认退回"}, testTaskSnapshots()); err != nil {
		t.Fatalf("refund uncertain: %v", err)
	}
	stored, _ = repo.GetBillingOrder(refundOrder.ID)
	if stored.Status != billingdto.BillingStatusRefunded || stored.ResolvedBy != "admin-1" {
		t.Fatalf("refunded order=%+v", stored)
	}
	if _, err := RefundUncertainBillingOrder(store, admin, refundOrder.ID, AdminRefundUncertainRequest{ReviewVersion: currentReviewVersion(t, store, refundOrder.ID), Note: "重复"}, testTaskSnapshots()); err == nil {
		t.Fatal("duplicate refund must conflict")
	}
	if _, err := RestoreRefundedBillingCharge(store, user, refundOrder.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, refundOrder.ID), AmountMicrocredits: 600, Note: "补扣"}, testTaskSnapshots()); err == nil {
		t.Fatal("non-admin restore must be rejected")
	}
	if _, err := RestoreRefundedBillingCharge(store, admin, refundOrder.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, refundOrder.ID), AmountMicrocredits: 600, Note: "补扣"}, testTaskSnapshots()); err != nil {
		t.Fatalf("restore refunded: %v", err)
	}
	stored, _ = repo.GetBillingOrder(refundOrder.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 600 {
		t.Fatalf("restored order=%+v", stored)
	}
	if _, err := RestoreRefundedBillingCharge(store, admin, refundOrder.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, refundOrder.ID), AmountMicrocredits: 600, Note: "重复"}, testTaskSnapshots()); err == nil {
		t.Fatal("duplicate restore must conflict")
	}

	tokenOrder := makeUncertain("k-manual-token", billingdto.BillingModeToken, 1_000_000, 0)
	if _, err := SettleUncertainBillingOrder(store, admin, tokenOrder.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, tokenOrder.ID), InputTokens: 100, OutputTokens: 50, Note: "提供 token 证据"}, testTaskSnapshots()); err == nil {
		t.Fatal("token order without configured prices should fail settlement")
	}
	stored, _ = repo.GetBillingOrder(tokenOrder.ID)
	if stored.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("failed manual settle changed order: %+v", stored)
	}
	var settlementAudits int64
	if err := store.Model(&audit.AdminAuditEvent{}).Where("action = ?", "billing_order.settle_uncertain").Count(&settlementAudits).Error; err != nil || settlementAudits != 1 {
		t.Fatalf("settle audit count=%d err=%v", settlementAudits, err)
	}
}

func TestMarkBillingRunningCASAndRestoreRequiresRefunded(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-state", ReservedAmountMicrocredits: 100, RequestHash: "h9",
	}, 100)
	if err := MarkBillingRunning(store, order.ID, "task-1"); err != nil {
		t.Fatal(err)
	}
	if err := MarkBillingRunning(store, order.ID, "task-1"); err != nil {
		t.Fatalf("running replay should be idempotent: %v", err)
	}
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeSucceeded}); err != nil {
		t.Fatal(err)
	}
	if err := MarkBillingRunning(store, order.ID, "task-2"); err == nil {
		t.Fatal("settled order must reject running transition")
	}
	// 非 refunded 订单恢复扣款必须 CAS 冲突。
	running := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u2", IdempotencyKey: "k-state-running", ReservedAmountMicrocredits: 100, RequestHash: "h10",
	}, 100)
	err := store.Transaction(func(tx *gorm.DB) error {
		locked, lockErr := billingrepository.LockBillingOrder(tx, running.ID)
		if lockErr != nil {
			return lockErr
		}
		return billingrepository.NewStore(tx).RestoreRefundedOrderWithAmountInTx(tx, locked, 100, "非法恢复", "")
	})
	if !errors.Is(err, billingrepository.ErrBillingStateConflict) {
		t.Fatalf("restore non-refunded err=%v", err)
	}
}

// TestManualSettlementCannotExceedChargeLimit 固化人工核对结算/恢复补扣必须同时受预授权金额与正数消费上限约束：
// 超过 ChargeLimit 的核定金额被拒绝且事务回滚，账单保持 uncertain/refunded、余额不变、不写结算审计。
func TestManualSettlementCannotExceedChargeLimit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	makeUncertain := func(key, mode string, reserved, unit, chargeLimit int64) *billingdto.BillingOrder {
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u1", IdempotencyKey: key, BillingMode: mode, Capability: "video",
			ReservedAmountMicrocredits: reserved, UnitPriceMicrocredits: unit, RequestHash: key,
			ChargeLimitSet: true, ChargeLimitMicrocredits: chargeLimit,
		}, reserved)
		if err := MarkBillingRunning(store, order.ID, ""); err != nil {
			t.Fatal(err)
		}
		if err := MarkBillingUncertain(store, order.ID, "待核对"); err != nil {
			t.Fatal(err)
		}
		return order
	}

	fixed := makeUncertain("k-charge-limit-fixed", billingdto.BillingModeFixedRequest, 2000, 0, 1000)
	version := currentReviewVersion(t, store, fixed.ID)
	_, err := SettleUncertainBillingOrder(store, admin, fixed.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: version, AmountMicrocredits: 1001, Note: "超过消费上限",
	}, testTaskSnapshots())
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("超过消费上限必须明确拒绝: err=%v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(fixed.ID)
	if stored.Status != billingdto.BillingStatusUncertain || stored.ResolvedBy != "" {
		t.Fatalf("超上限拒绝不得改变待核对状态: %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 0 || account.ReservedMicrocredits != 2000 {
		t.Fatalf("超上限拒绝不得扣款或释放预占: %+v", account)
	}
	var settleAudits int64
	if err := store.Model(&audit.AdminAuditEvent{}).Where("action = ? AND target_id = ?", "billing_order.settle_uncertain", fixed.ID).Count(&settleAudits).Error; err != nil || settleAudits != 0 {
		t.Fatalf("超上限拒绝不得写结算审计: count=%d err=%v", settleAudits, err)
	}
	// 恰好等于消费上限（小于预授权）允许结算，实际扣款不超过上限。
	if _, err := SettleUncertainBillingOrder(store, admin, fixed.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: version, AmountMicrocredits: 1000, Note: "按消费上限结算",
	}, testTaskSnapshots()); err != nil {
		t.Fatalf("等于消费上限应允许结算: %v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(fixed.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 1000 {
		t.Fatalf("按消费上限结算结果异常: %+v", stored)
	}

	// 按秒证据计算出的金额超过消费上限同样拒绝，账单保持待核对。
	perSecond := makeUncertain("k-charge-limit-second", billingdto.BillingModePerSecond, 2000, 500, 1000)
	_, err = SettleUncertainBillingOrder(store, admin, perSecond.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, perSecond.ID), DurationMs: 2500, Note: "实测时长超上限",
	}, testTaskSnapshots())
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("按秒核定超过消费上限必须拒绝: err=%v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(perSecond.ID)
	if stored.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("按秒超上限后账单必须保持待核对: %+v", stored)
	}

	// 已退款账单的显式恢复补扣同样不得突破消费上限。
	refunded := makeUncertain("k-charge-limit-restore", billingdto.BillingModeFixedRequest, 2000, 0, 1000)
	if _, err := RefundUncertainBillingOrder(store, admin, refunded.ID, AdminRefundUncertainRequest{
		ReviewVersion: currentReviewVersion(t, store, refunded.ID), Note: "退回待补扣",
	}, testTaskSnapshots()); err != nil {
		t.Fatalf("退款失败: %v", err)
	}
	_, err = RestoreRefundedBillingCharge(store, admin, refunded.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, refunded.ID), AmountMicrocredits: 1001, Note: "超上限补扣",
	}, testTaskSnapshots())
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("恢复补扣超过消费上限必须拒绝: err=%v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(refunded.ID)
	if stored.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("恢复补扣拒绝后账单必须保持已退款: %+v", stored)
	}
}
