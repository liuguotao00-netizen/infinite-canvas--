package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/observability"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestTaskCancelRecordsStateTransitionMetric(t *testing.T) {
	store := testdb.OpenTestDB(t)
	metrics := observability.NewMetrics()
	svc := New(store, Deps{
		Billing: BillingDeps{FinalizeTaskOutcomeInTx: func(*gorm.DB, string, billingdto.TaskSettlementOutcome) error { return nil }},
		Metrics: metrics,
	})
	task := generationdto.Task{
		ID: "task-metric-cancel", UserID: "u-metric-task", Type: "canvas_image",
		Status: taskstate.TaskStatusRunning, RouteRun: 1, CreatedAt: time.Now(),
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := svc.CancelTask(Actor{ID: "u-metric-task"}, task.ID); err != nil {
		t.Fatal(err)
	}
	got := metrics.SampleValue("task_state_transitions_total", map[string]string{
		"type": "canvas_image", "from": string(taskstate.TaskStatusRunning), "to": string(taskstate.TaskStatusCancelled),
	})
	if got < 1 {
		t.Fatalf("task transition metric=%v", got)
	}
}

func TestCreateTaskRecordsResultMetrics(t *testing.T) {
	store := testdb.OpenTestDB(t)
	submitCalls, reserved := 0, 0
	metrics := observability.NewMetrics()
	svc := idempotentWorkflowCreateService(t, store, &submitCalls, &reserved)
	svc.metrics = metrics
	req := generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张图", Source: "canvas", ClientTaskID: "client-metric", IdempotencyKey: "metric-op",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1"}},
	}
	if _, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req)); err != nil {
		t.Fatal(err)
	}
	req.Prompt = "另一张图"
	if _, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req)); err == nil {
		t.Fatal("expected idempotency conflict")
	}
	if _, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张图", Source: "canvas",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1"}},
	}); err == nil {
		t.Fatal("expected missing idempotencyKey")
	}
	if got := metrics.SampleValue("task_create_results_total", map[string]string{"result": "created"}); got != 1 {
		t.Fatalf("created=%v", got)
	}
	if got := metrics.SampleValue("task_create_results_total", map[string]string{"result": "replayed"}); got != 1 {
		t.Fatalf("replayed=%v", got)
	}
	if got := metrics.SampleValue("task_create_results_total", map[string]string{"result": "idempotency_conflict"}); got != 1 {
		t.Fatalf("conflict=%v", got)
	}
	if got := metrics.SampleValue("task_create_results_total", map[string]string{"result": "error"}); got != 0 {
		t.Fatalf("business validation counted as error=%v", got)
	}
}

func TestTaskCleanupRecordsResultAndPendingMetrics(t *testing.T) {
	store := testdb.OpenTestDB(t)
	seedCleanupResource(t, store, "res-metric-unique", "u1")
	seedCleanupResource(t, store, "res-metric-keep", "u1")
	seedHiddenImageTask(t, store, "task-metric-unique", "res-metric-unique")
	seedHiddenImageTask(t, store, "task-metric-keep", "res-metric-keep")
	visible := generationdto.Task{
		ID: "task-metric-visible", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded,
		ResultJSON: `{"media":[{"storageKey":"resource:res-metric-keep"}]}`,
	}
	if err := generationrepository.NewStore(store).CreateTask(&visible); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).UpsertImageGenerationLogs("u1", []generationmodel.ImageGenerationLog{{
		ID: "hist-metric-keep", TaskID: visible.ID, ImageID: "res-metric-keep", Status: "succeeded",
		PayloadJSON: `{"storageKey":"resource:res-metric-keep"}`, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}}); err != nil {
		t.Fatal(err)
	}
	metrics := observability.NewMetrics()
	svc := cleanupGenerationService(store, cleanupStorageService(store, cleanupRefLookup{store: store}))
	svc.metrics = metrics
	svc.cleanupTaskContentsOnce(context.Background(), time.Now())
	if got := metrics.SampleValue("task_cleanup_results_total", map[string]string{"kind": "hidden_task", "result": "deleted"}); got < 2 {
		t.Fatalf("hidden deleted=%v", got)
	}
	if got := metrics.SampleValue("task_cleanup_results_total", map[string]string{"kind": "resource", "result": "deleted"}); got < 1 {
		t.Fatalf("resource deleted=%v", got)
	}
	if got := metrics.SampleValue("task_cleanup_results_total", map[string]string{"kind": "resource", "result": "retained"}); got < 1 {
		t.Fatalf("resource retained=%v", got)
	}
	if got := metrics.SampleValue("worker_pending_items", map[string]string{"queue": "task_content_cleanup"}); got < 2 {
		t.Fatalf("cleanup pending=%v", got)
	}

	var cursor *generationrepository.BillingReconcileCursor
	svc.reconcileBillingOnce(context.Background(), &cursor)
	if got := metrics.SampleValue("worker_pending_items", map[string]string{"queue": "task_billing_reconcile"}); got != 0 {
		t.Fatalf("reconcile pending=%v", got)
	}
}
