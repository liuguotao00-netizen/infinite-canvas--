package service

import (
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

func seedReviewTask(t *testing.T, store *gorm.DB, id, userID, status, orderID string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.Exec(`INSERT INTO tasks (id, user_id, idempotency_key, request_hash, execution_kind, status, billing_order_id, created_at, updated_at, storage_bytes) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		id, userID, "idem-"+id, "hash-"+id, "standard", status, orderID, now, now).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReconcileActiveTaskDoesNotSettleOrRefund(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-active", ReservedAmountMicrocredits: 1000, RequestHash: "h-active", TaskID: "task-active",
	}, 2000)
	if err := MarkBillingRunning(store, order.ID, "up-active"); err != nil {
		t.Fatal(err)
	}
	seedReviewTask(t, store, "task-active", "u1", "running", order.ID)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	result, err := ReconcileBillingOrder(store, admin, order.ID, AdminReconcileBillingRequest{ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "核查活动单"}, testTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "processing" || !result.StillRunning {
		t.Fatalf("active reconcile=%+v", result)
	}
	if result.QueryKind != TaskQueryNoExecutor || result.QueryMessage == "" {
		t.Fatalf("nil querier must explain missing executor: %+v", result)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusRunning {
		t.Fatalf("active order changed: %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 1000 || account.ReservedMicrocredits != 1000 {
		t.Fatalf("active reconcile moved funds: %+v", account)
	}
	if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, order.ID), AmountMicrocredits: 1000, Note: "直接结算"}, testTaskSnapshots()); err == nil {
		t.Fatal("active running order must not settle")
	}
}

func TestReconcileUnauthorizedAndVersionConflict(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-auth", ReservedAmountMicrocredits: 500, RequestHash: "h-auth",
	}, 500)
	if err := MarkBillingUncertain(store, order.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	user := usersdto.Actor{ID: "u1", Role: "user"}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	if _, err := ReconcileBillingOrder(store, user, order.ID, AdminReconcileBillingRequest{ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "无权限"}, testTaskSnapshots()); err == nil {
		t.Fatal("non-admin reconcile must fail")
	}
	if _, err := ReconcileBillingOrder(store, admin, order.ID, AdminReconcileBillingRequest{ReviewVersion: "stale", Note: "旧版本"}, testTaskSnapshots()); err == nil {
		t.Fatal("stale reviewVersion must conflict")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != 409 {
		t.Fatalf("stale version err=%v", err)
	}
}

func TestBatchReviewDedupConflictAndPartialFailure(t *testing.T) {
	store := testdb.OpenTestDB(t)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	first := seedBillingOrder(t, store, billingdto.BillingOrder{UserID: "u1", IdempotencyKey: "k-b1", ReservedAmountMicrocredits: 400, RequestHash: "hb1"}, 800)
	second := seedBillingOrder(t, store, billingdto.BillingOrder{UserID: "u1", IdempotencyKey: "k-b2", ReservedAmountMicrocredits: 400, RequestHash: "hb2"}, 0)
	if err := MarkBillingUncertain(store, first.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	if err := MarkBillingUncertain(store, second.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	if _, err := ReviewBillingOrders(store, admin, AdminBillingBatchReviewRequest{Items: nil, Note: "空"}, testTaskSnapshots()); err == nil {
		t.Fatal("empty batch must fail")
	}
	tooMany := make([]AdminBillingBatchItem, 101)
	for i := range tooMany {
		tooMany[i] = AdminBillingBatchItem{ID: fmt.Sprintf("x-%d", i), Action: BillingReviewActionReconcile, ReviewVersion: "v", Note: "n"}
	}
	if _, err := ReviewBillingOrders(store, admin, AdminBillingBatchReviewRequest{Items: tooMany, Note: "超限"}, testTaskSnapshots()); err == nil {
		t.Fatal("101 items must fail")
	}
	if _, err := ReviewBillingOrders(store, admin, AdminBillingBatchReviewRequest{Items: []AdminBillingBatchItem{
		{ID: first.ID, Action: BillingReviewActionSettle, ReviewVersion: currentReviewVersion(t, store, first.ID), Note: "结"},
		{ID: first.ID, Action: BillingReviewActionRefund, ReviewVersion: currentReviewVersion(t, store, first.ID), Note: "退"},
	}}, testTaskSnapshots()); err == nil {
		t.Fatal("conflict actions must reject whole batch")
	}
	result, err := ReviewBillingOrders(store, admin, AdminBillingBatchReviewRequest{Note: "批量处理", Items: []AdminBillingBatchItem{
		{ID: first.ID, Action: BillingReviewActionSettle, ReviewVersion: currentReviewVersion(t, store, first.ID), AmountMicrocredits: 400},
		{ID: first.ID, Action: BillingReviewActionSettle, ReviewVersion: currentReviewVersion(t, store, first.ID), AmountMicrocredits: 400},
		{ID: second.ID, Action: BillingReviewActionSettle, ReviewVersion: "stale", AmountMicrocredits: 400},
		{ID: "missing", Action: BillingReviewActionRefund, ReviewVersion: "v"},
	}}, testTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 3 {
		t.Fatalf("deduped items=%d", len(result.Items))
	}
	if result.SucceededCount != 1 || result.FailedCount != 2 {
		t.Fatalf("batch result=%+v", result)
	}
}

func TestSettleBillingDoesNotRestoreRefunded(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-no-auto", ReservedAmountMicrocredits: 700, RequestHash: "h-no-auto",
	}, 700)
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeFailed, Reason: "失败退款"}); err != nil {
		t.Fatal(err)
	}
	if err := (SettlementSources{}).SettleBilling(store, order.ID, "late"); err != nil {
		t.Fatal(err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("late settle auto charged: %+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 700 {
		t.Fatalf("late settle changed balance: %+v", account)
	}
}

func TestRestoreWaiveKeepsRefundedAndAudits(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-waive", ReservedAmountMicrocredits: 300, RequestHash: "h-waive",
	}, 300)
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeFailed, Reason: "失败"}); err != nil {
		t.Fatal(err)
	}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	if _, err := RestoreRefundedBillingCharge(store, admin, order.ID, AdminSettlementEvidenceRequest{ReviewVersion: currentReviewVersion(t, store, order.ID), Action: "waive", Note: "免除补扣"}, testTaskSnapshots()); err != nil {
		t.Fatal(err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("waive changed status: %+v", stored)
	}
	var n int64
	if err := store.Model(&audit.AdminAuditEvent{}).Where("action = ?", "billing_order.restore_waive").Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("waive audit=%d err=%v", n, err)
	}
}

type stubUpstreamHTTPStatusErr struct {
	code int
}

func (e stubUpstreamHTTPStatusErr) Error() string           { return fmt.Sprintf("upstream http %d", e.code) }
func (e stubUpstreamHTTPStatusErr) UpstreamHTTPStatus() int { return e.code }

func TestBillingFailureUncertainUsesTypedErrors(t *testing.T) {
	if BillingFailureUncertain(nil) {
		t.Fatal("nil must be certain")
	}
	if BillingFailureUncertain(kernel.BadRequest("提示词不能为空")) {
		t.Fatal("business validation must not be treated as uncertain")
	}
	rateLimitedAppErr := &kernel.AppError{Status: 429, Reason: kernel.ReasonRateLimited, Message: "请求过于频繁", Retryable: true}
	if BillingFailureUncertain(rateLimitedAppErr) {
		t.Fatal("429 definitive rejection must not be uncertain even when Retryable=true")
	}
	for _, code := range []int{400, 401, 403, 404, 422, 429} {
		if BillingFailureUncertain(stubUpstreamHTTPStatusErr{code: code}) {
			t.Fatalf("definitive upstream %d must not be uncertain", code)
		}
		if BillingFailureUncertain(fmt.Errorf("wrapped: %w", stubUpstreamHTTPStatusErr{code: code})) {
			t.Fatalf("wrapped definitive upstream %d must not be uncertain", code)
		}
	}
	if !BillingFailureUncertain(kernel.Conflict("重复提交冲突")) {
		t.Fatal("409 conflict may already be in-flight and must be treated as uncertain")
	}
	for _, code := range []int{408, 409, 425, 500, 502, 504} {
		if !BillingFailureUncertain(stubUpstreamHTTPStatusErr{code: code}) {
			t.Fatalf("ambiguous/5xx upstream %d must be uncertain", code)
		}
		// 即使外层被包装进 400 AppError，底层携带 5xx/408/409/425 上游状态码时依然必须判定为 uncertain。
		wrapped := kernel.BadRequest("bad")
		wrapped.Cause = stubUpstreamHTTPStatusErr{code: code}
		if !BillingFailureUncertain(wrapped) {
			t.Fatalf("400 AppError wrapping upstream %d must still be uncertain", code)
		}
	}
}

func TestBillingFailureRequiresReviewImageUsage429Vs502(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u-img-429", IdempotencyKey: "k-img-429", BillingMode: billingdto.BillingModeImageUsage,
		Capability: "image", ReservedAmountMicrocredits: 2_000_000, RequestHash: "h-img-429",
	}, 2_000_000)
	sources := SettlementSources{
		SuccessfulCreate: func(*gorm.DB, string) (bool, error) { return false, nil },
		IsUpstreamStatus: func(err error) bool {
			var s stubUpstreamHTTPStatusErr
			return s.code != 0 || err != nil // 即使外部注入宽泛返回 true，settlement 内部也必须豁免明确 4xx/429 未建单错误
		},
	}
	if sources.BillingFailureRequiresReview(store, order.ID, "task-img-429", stubUpstreamHTTPStatusErr{code: 429}) {
		t.Fatal("image_usage order with upstream 429 unsubmitted error must NOT require review (must auto-refund)")
	}
	if !sources.BillingFailureRequiresReview(store, order.ID, "task-img-502", stubUpstreamHTTPStatusErr{code: 502}) {
		t.Fatal("image_usage order with upstream 502 must require review (uncertain)")
	}
}

func TestConcurrentSettleSameReviewVersionOnlyOnce(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-race-review", ReservedAmountMicrocredits: 800, RequestHash: "h-race-review",
	}, 800)
	if err := MarkBillingUncertain(store, order.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	version := currentReviewVersion(t, store, order.ID)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{
				ReviewVersion: version, AmountMicrocredits: 500, Note: "并发结算",
			}, testTaskSnapshots())
		}(i)
	}
	wg.Wait()
	okCount := 0
	for _, err := range errs {
		if err == nil {
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("concurrent settle successes=%d errs=%v", okCount, errs)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 500 {
		t.Fatalf("concurrent settle stored=%+v", stored)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 300 || account.ReservedMicrocredits != 0 {
		t.Fatalf("concurrent settle account=%+v", account)
	}
}
