package service

import (
	"context"
	"errors"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/database"
)

type stubTaskQuerier struct {
	result TaskExecutorQueryResult
	err    error
	calls  int
}

func (s *stubTaskQuerier) QueryTask(context.Context, TaskExecutorQueryRequest) (TaskExecutorQueryResult, error) {
	s.calls++
	return s.result, s.err
}

func TestReconcileQuerierUnsupportedDoesNotRefund(t *testing.T) {
	store := database.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-unsup", ReservedAmountMicrocredits: 600, RequestHash: "h-unsup", TaskID: "task-unsup",
	}, 600)
	if err := MarkBillingRunning(store, order.ID, "up-unsup"); err != nil {
		t.Fatal(err)
	}
	seedReviewTask(t, store, "task-unsup", "u1", "running", order.ID)
	querier := &stubTaskQuerier{result: TaskExecutorQueryResult{Kind: TaskQueryUnsupported}}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	result, err := ReconcileBillingOrderWithQuerier(context.Background(), store, admin, order.ID, AdminReconcileBillingRequest{
		ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "不支持查单",
	}, querier, testTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if querier.calls != 1 || result.QueryKind != TaskQueryUnsupported || result.Outcome != "processing" {
		t.Fatalf("unsupported query=%+v calls=%d", result, querier.calls)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusRunning {
		t.Fatalf("unsupported query changed order: %+v", stored)
	}
}

func TestReconcileQuerierFailedWithoutEvidenceMarksUncertain(t *testing.T) {
	store := database.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-qfail", ReservedAmountMicrocredits: 700, RequestHash: "h-qfail", TaskID: "task-qfail",
	}, 700)
	if err := MarkBillingRunning(store, order.ID, "up-qfail"); err != nil {
		t.Fatal(err)
	}
	seedReviewTask(t, store, "task-qfail", "u1", "running", order.ID)
	querier := &stubTaskQuerier{result: TaskExecutorQueryResult{Kind: TaskQueryTerminal, Status: billingdto.TaskOutcomeFailed}}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	result, err := ReconcileBillingOrderWithQuerier(context.Background(), store, admin, order.ID, AdminReconcileBillingRequest{
		ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "失败但无证据",
	}, querier, testTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("missing evidence must not refund: %+v", result)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 0 || account.ReservedMicrocredits != 700 {
		t.Fatalf("missing evidence moved funds: %+v", account)
	}
}

func TestReconcileQuerierSucceededSettlesFromEvidence(t *testing.T) {
	store := database.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-qok", ReservedAmountMicrocredits: 1000, RequestHash: "h-qok", TaskID: "task-qok",
	}, 1000)
	if err := MarkBillingRunning(store, order.ID, "up-qok"); err != nil {
		t.Fatal(err)
	}
	seedReviewTask(t, store, "task-qok", "u1", "running", order.ID)
	querier := &stubTaskQuerier{result: TaskExecutorQueryResult{
		Kind: TaskQueryTerminal, Status: billingdto.TaskOutcomeSucceeded, ProviderRequestID: "up-qok",
		Evidence: billingdto.SettlementEvidence{Delivered: true, ProviderSubmitted: true},
	}}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	result, err := ReconcileBillingOrderWithQuerier(context.Background(), store, admin, order.ID, AdminReconcileBillingRequest{
		ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "查单成功",
	}, querier, testTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != billingdto.BillingStatusSettled {
		t.Fatalf("succeeded query=%+v", result)
	}
	account := orderAccount(t, store, "u1")
	if account.AvailableMicrocredits != 0 || account.ReservedMicrocredits != 0 {
		t.Fatalf("succeeded query account=%+v", account)
	}
}

func TestReconcileQuerierErrorDoesNotRefund(t *testing.T) {
	store := database.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-qerr", ReservedAmountMicrocredits: 400, RequestHash: "h-qerr", TaskID: "task-qerr",
	}, 400)
	if err := MarkBillingRunning(store, order.ID, "up-qerr"); err != nil {
		t.Fatal(err)
	}
	seedReviewTask(t, store, "task-qerr", "u1", "running", order.ID)
	querier := &stubTaskQuerier{err: errors.New("upstream down")}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	result, err := ReconcileBillingOrderWithQuerier(context.Background(), store, admin, order.ID, AdminReconcileBillingRequest{
		ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "查单失败",
	}, querier, testTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if result.QueryKind != TaskQueryFailed || result.Outcome != "processing" {
		t.Fatalf("query error=%+v", result)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusRunning {
		t.Fatalf("query error changed order: %+v", stored)
	}
}

func TestReconcileStaleVersionSkipsQuerier(t *testing.T) {
	store := database.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-qstale", ReservedAmountMicrocredits: 300, RequestHash: "h-qstale", TaskID: "task-qstale",
	}, 300)
	seedReviewTask(t, store, "task-qstale", "u1", "running", order.ID)
	querier := &stubTaskQuerier{result: TaskExecutorQueryResult{Kind: TaskQueryPending}}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	if _, err := ReconcileBillingOrderWithQuerier(context.Background(), store, admin, order.ID, AdminReconcileBillingRequest{
		ReviewVersion: "stale", Note: "旧版本",
	}, querier, testTaskSnapshots()); err == nil {
		t.Fatal("stale version must fail")
	}
	if querier.calls != 0 {
		t.Fatalf("stale version queried executor %d times", querier.calls)
	}
}
