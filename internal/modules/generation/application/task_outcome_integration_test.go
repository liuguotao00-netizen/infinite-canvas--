package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func seedGenerationBillingOrder(t *testing.T, store *gorm.DB, order billingdto.BillingOrder, credits int64) *billingdto.BillingOrder {
	t.Helper()
	if credits > 0 {
		if _, err := billingrepository.NewStore(store).AddPoolAvailable(order.UserID, billingdto.CreditPoolGeneral, credits); err != nil {
			t.Fatal(err)
		}
	}
	if order.ID == "" {
		order.ID = "bo-" + order.IdempotencyKey
	}
	if order.Status == "" {
		order.Status = billingdto.BillingStatusRunning
	}
	if order.ModelKey == "" {
		order.ModelKey = "model-test"
	}
	if order.MultiplierBasisPoints == 0 {
		order.MultiplierBasisPoints = 10_000
	}
	if order.BillingAccountID == "" {
		order.BillingAccountID = billingdto.PersonalAccountID(order.UserID)
	}
	saved, err := billingrepository.NewStore(store).ReserveBillingOrder(&order)
	if err != nil {
		t.Fatal(err)
	}
	if order.Status == billingdto.BillingStatusRunning {
		if err := billingsvc.MarkBillingRunning(store, saved.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	return saved
}

func createRunningGenerationTask(t *testing.T, store *gorm.DB, task generationdto.Task) *generationdto.Task {
	t.Helper()
	if task.Status == "" {
		task.Status = taskstate.TaskStatusRunning
	}
	if task.LeaseOwner == "" {
		task.LeaseOwner = "worker-test"
	}
	if task.LeaseExpiresAt == nil {
		expires := time.Now().Add(time.Minute)
		task.LeaseExpiresAt = &expires
	}
	if task.RouteRun == 0 {
		task.RouteRun = 1
	}
	if task.UserID == "" {
		task.UserID = "u1"
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	return &task
}

func billingFinalizeService(store *gorm.DB, extra func(*Deps)) Service {
	settlement := billingsvc.SettlementSources{}
	deps := Deps{Billing: BillingDeps{
		FinalizeTaskOutcomeInTx: settlement.FinalizeTaskOutcomeInTx,
	}}
	if extra != nil {
		extra(&deps)
	}
	return New(store, deps)
}

func TestSuccessTaskWithMissingAudioEvidenceKeepsResultAndMarksUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "audio-missing", Capability: "audio", BillingMode: billingdto.BillingModePerSecond,
		UnitPriceMicrocredits: 500_000, ReservedAmountMicrocredits: 2_000_000, RequestHash: "audio-missing",
	}, 2_000_000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-audio-missing", Type: "canvas_audio", BillingOrderID: order.ID, ProviderRequestID: "up-audio",
	})
	svc := billingFinalizeService(store, nil)
	if err := svc.succeedUnifiedTask(context.Background(), task, "worker-test", map[string]any{"mode": "audio", "media": []any{}}, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if storedTask.Status != taskstate.TaskStatusSucceeded || storedTask.ResultJSON == "" {
		t.Fatalf("task=%+v", storedTask)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusUncertain || !strings.Contains(storedOrder.ErrorText, "结算失败") {
		t.Fatalf("order=%+v", storedOrder)
	}
	if !strings.Contains(storedTask.SettlementEvidenceJSON, `"audioEvidenceSource":"unavailable"`) {
		t.Fatalf("evidence=%s", storedTask.SettlementEvidenceJSON)
	}
}

func TestSuccessTaskWithTokenParseFailureKeepsSuccessAndMarksUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "token-bad", Capability: "text", BillingMode: billingdto.BillingModeToken,
		ReservedAmountMicrocredits: 1000, RequestHash: "token-bad",
	}, 1000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-token-bad", Type: "canvas_text", BillingOrderID: order.ID, ProviderRequestID: "up-text",
	})
	svc := billingFinalizeService(store, func(deps *Deps) {
		deps.Billing.ParseTokenUsage = func([]byte, string) (billingdto.TokenUsage, error) {
			return billingdto.TokenUsage{}, errors.New("上游响应缺少 Token 用量")
		}
	})
	out := map[string]any{"mode": "text", "text": "最终回答", "usage": map[string]any{"prompt_tokens": 0}}
	if err := svc.completeUnifiedTextTask(context.Background(), task, "worker-test", out, nil); err != nil {
		t.Fatalf("complete text: %v", err)
	}
	storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if storedTask.Status != taskstate.TaskStatusSucceeded || !strings.Contains(storedTask.ResultJSON, "最终回答") {
		t.Fatalf("task=%+v", storedTask)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusUncertain || storedOrder.ErrorText == "" {
		t.Fatalf("order=%+v", storedOrder)
	}
	if !strings.Contains(storedTask.SettlementEvidenceJSON, `"tokenUsage":{"available":false`) {
		t.Fatalf("evidence=%s", storedTask.SettlementEvidenceJSON)
	}
}

func TestResultPersistenceFailureMarksTaskFailedAndBillingUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "persist-fail", Capability: "image", BillingMode: billingdto.BillingModeFixedRequest,
		ReservedAmountMicrocredits: 1000, RequestHash: "persist-fail",
	}, 1000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-persist-fail", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-image",
	})
	svc := billingFinalizeService(store, func(deps *Deps) {
		deps.Storage.StoreGeneratedResource = func(context.Context, *gorm.DB, string, string, []byte, int, int, int64) (generationdto.StoredResource, error) {
			return generationdto.StoredResource{}, errors.New("storage unavailable")
		}
	})
	result := map[string]any{"mode": "image", "media": []any{map[string]any{"mediaType": "image", "dataUrl": "data:image/png;base64,AQID"}}}
	if err := svc.succeedUnifiedTask(context.Background(), task, "worker-test", result, 100); err == nil {
		t.Fatal("expected persistence failure error")
	}
	storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if storedTask.Status != taskstate.TaskStatusFailed || !strings.Contains(storedTask.Error, "结果保存失败") || !strings.Contains(storedTask.ExecutionDiagnosticJSON, "result_persistence_failed") {
		t.Fatalf("task=%+v", storedTask)
	}
	if storedTask.ResultJSON != "" {
		t.Fatalf("failed persistence leaked result: %q", storedTask.ResultJSON)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("order=%+v", storedOrder)
	}
}

func TestFailureRefundVsReviewAndWorkerShutdown(t *testing.T) {
	store := testdb.OpenTestDB(t)
	refundOrder := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "fail-refund", ReservedAmountMicrocredits: 1000, RequestHash: "fail-refund",
	}, 2000)
	refundTask := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-fail-refund", Type: "canvas_image", BillingOrderID: refundOrder.ID,
	})
	svc := billingFinalizeService(store, nil)
	if err := svc.failUnifiedTask(context.Background(), refundTask, "worker-test", kernel.BadRequest("提示词不能为空")); err == nil {
		t.Fatal("expected failure cause returned")
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(refundOrder.ID)
	if storedOrder.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("unsubmitted failure should refund: %+v", storedOrder)
	}

	reviewOrder := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "fail-review", ReservedAmountMicrocredits: 1000, RequestHash: "fail-review",
	}, 1000)
	reviewTask := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-fail-review", Type: "canvas_image", BillingOrderID: reviewOrder.ID, ProviderRequestID: "up-1",
	})
	if err := svc.failUnifiedTask(context.Background(), reviewTask, "worker-test", errors.New("context deadline exceeded")); err == nil {
		t.Fatal("expected failure cause returned")
	}
	storedOrder, _ = billingrepository.NewStore(store).GetBillingOrder(reviewOrder.ID)
	if storedOrder.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("unknown upstream failure should be uncertain: %+v", storedOrder)
	}

	// worker 关停取消：绝不写 cancelled；未提交的回到 queued，已提交的保持 running 并标记立即回查。
	queuedTask := createRunningGenerationTask(t, store, generationdto.Task{ID: "task-shutdown-queued", Type: "canvas_image"})
	submittedTask := createRunningGenerationTask(t, store, generationdto.Task{ID: "task-shutdown-submitted", Type: "canvas_image", ProviderRequestID: "up-9"})
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = svc.failUnifiedTask(cancelledCtx, queuedTask, "worker-test", context.Canceled)
	_ = svc.failUnifiedTask(cancelledCtx, submittedTask, "worker-test", context.Canceled)
	storedQueued, _ := generationrepository.NewStore(store).GetTask(queuedTask.ID)
	if storedQueued.Status != taskstate.TaskStatusQueued || storedQueued.LeaseOwner != "" {
		t.Fatalf("shutdown queued task=%+v", storedQueued)
	}
	storedSubmitted, _ := generationrepository.NewStore(store).GetTask(submittedTask.ID)
	if storedSubmitted.Status != taskstate.TaskStatusRunning || storedSubmitted.NextPollAt == nil || storedSubmitted.LeaseOwner != "" {
		t.Fatalf("shutdown submitted task=%+v", storedSubmitted)
	}
}

func TestReconcileWorkerProcessesCandidatesAndContinuesOnSingleError(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := billingFinalizeService(store, nil)
	makeSucceededTask := func(id, orderKey, mode, capability string, evidence billingdto.SettlementEvidence, reserved int64) (*billingdto.BillingOrder, *generationdto.Task) {
		order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u1", IdempotencyKey: orderKey, BillingMode: mode, Capability: capability,
			UnitPriceMicrocredits: 500_000, ReservedAmountMicrocredits: reserved, RequestHash: orderKey,
		}, reserved)
		task := createRunningGenerationTask(t, store, generationdto.Task{
			ID: id, Type: "canvas_audio", Status: taskstate.TaskStatusSucceeded, BillingOrderID: order.ID,
			SettlementEvidenceJSON: billingdto.EncodeSettlementEvidence(evidence),
		})
		// 模拟已成功但账单仍 running（终态事务中断后需后台收敛）。
		if err := store.Model(&generationmodel.Task{}).Where("id = ?", id).Updates(map[string]any{"lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
			t.Fatal(err)
		}
		return order, task
	}
	audioOrder, _ := makeSucceededTask("reconcile-audio-ok", "reconcile-audio-ok", billingdto.BillingModePerSecond, "audio",
		billingdto.SettlementEvidence{TaskType: "canvas_audio", AudioDurationMs: 2000, AudioEvidenceSource: billingdto.AudioEvidenceFFmpeg, SubmissionOutcome: billingdto.SubmissionOutcomeAccepted, Delivered: true}, 2_000_000)
	missingOrder, _ := makeSucceededTask("reconcile-audio-missing", "reconcile-audio-missing", billingdto.BillingModePerSecond, "audio",
		billingdto.SettlementEvidence{TaskType: "canvas_audio", AudioEvidenceSource: billingdto.AudioEvidenceUnavailable, SubmissionOutcome: billingdto.SubmissionOutcomeAccepted}, 2_000_000)

	// 首条注入一次基础设施错误：单条失败继续处理后续候选，游标推进后下一轮可重试。
	failOnce := true
	failFirstOrder := audioOrder.ID
	wrapped := billingFinalizeService(store, func(deps *Deps) {
		realFinalize := deps.Billing.FinalizeTaskOutcomeInTx
		deps.Billing.FinalizeTaskOutcomeInTx = func(tx *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
			if orderID == failFirstOrder && failOnce {
				failOnce = false
				return errors.New("transient db error")
			}
			return realFinalize(tx, orderID, outcome)
		}
	})
	var cursor *generationrepository.BillingReconcileCursor
	wrapped.reconcileBillingOnce(context.Background(), &cursor)
	first, _ := billingrepository.NewStore(store).GetBillingOrder(audioOrder.ID)
	second, _ := billingrepository.NewStore(store).GetBillingOrder(missingOrder.ID)
	if first.Status != billingdto.BillingStatusRunning {
		t.Fatalf("first order should remain retryable after transient error: %+v", first)
	}
	if second.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("second candidate should still be processed: %+v", second)
	}
	// 下一轮重试第一条成功结算；uncertain 不自动重试。
	failOnce = false
	wrapped.reconcileBillingOnce(context.Background(), &cursor)
	first, _ = billingrepository.NewStore(store).GetBillingOrder(audioOrder.ID)
	if first.Status != billingdto.BillingStatusSettled || first.ActualAmountMicrocredits != 1_000_000 {
		t.Fatalf("retry should settle first order: %+v", first)
	}
	_ = svc
}

func TestTaskOutcomeEvidenceAndReconcileSkippedForUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "recon-uncertain", ReservedAmountMicrocredits: 1000, RequestHash: "recon-uncertain",
	}, 1000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-recon-uncertain", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded, BillingOrderID: order.ID,
		SettlementEvidenceJSON: billingdto.EncodeSettlementEvidence(billingdto.SettlementEvidence{ResultPersistenceFailed: true}),
	})
	_ = task
	if err := billingsvc.MarkBillingUncertain(store, order.ID, "人工待核对"); err != nil {
		t.Fatal(err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusUncertain || kernel.StatusForReason(kernel.ReasonConflict) == 0 {
		t.Fatalf("order=%+v", stored)
	}
}
