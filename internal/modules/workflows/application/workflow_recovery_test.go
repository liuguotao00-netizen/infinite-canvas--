package application

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestRecoverStalePreparedWorkflowTasksCompensatesFailedBilling(t *testing.T) {
	store := database.OpenTestDB(t)
	type finalized struct {
		orderID    string
		status     string
		review     bool
		submission string
	}
	refunded := []finalized{}
	svc := New(store, Deps{
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			refunded = append(refunded, finalized{orderID: orderID, status: outcome.Status, review: outcome.Review, submission: outcome.Evidence.SubmissionOutcome})
			return nil
		},
	})
	old := time.Now().Add(-10 * time.Minute).UTC()
	rows := []generationdto.Task{
		{
			ID: "wf-image-stale", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
			Status: taskstate.TaskStatusQueued, BillingOrderID: "order-stale", Model: "wf-model",
			InputJSON: `{"_exec":{"channelId":"ch-1","channelName":"渠道"}}`, CreatedAt: old, UpdatedAt: old,
		},
		{
			ID: "wf-image-bridge", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderComfyUI,
			Status: taskstate.TaskStatusQueued, BillingOrderID: "order-bridge", Model: "wf-model",
			InputJSON: `{"_exec":{"channelId":"ch-2"}}`, CreatedAt: old, UpdatedAt: old,
		},
	}
	for i := range rows {
		if err := generationrepository.NewStore(store).CreateTask(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if err := store.Create(&workflowsmodel.ComfyBridgeRequest{
		ID: "req-bridge", BridgeID: "bridge-1", OwnerScope: "system", OwnerID: "system",
		TaskID: "wf-image-bridge", Kind: "image", Status: "pending", PayloadJSON: `{}`,
		ExpiresAt: now.Add(time.Hour), CreatedAt: old, UpdatedAt: old,
	}).Error; err != nil {
		t.Fatal(err)
	}

	recovered, err := svc.RecoverStalePreparedWorkflowTasks(context.Background(), time.Now().Add(-5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if recovered != 1 {
		t.Fatalf("recovered = %d, want 1", recovered)
	}
	if len(refunded) != 1 || refunded[0].orderID != "order-stale" || refunded[0].status != "failed" || refunded[0].review || refunded[0].submission != "not_submitted" {
		t.Fatalf("refunded = %+v", refunded)
	}
	stale, _ := generationrepository.NewStore(store).GetTask("wf-image-stale")
	if stale == nil || stale.Status != taskstate.TaskStatusFailed || stale.Error == "" {
		t.Fatalf("stale task = %+v", stale)
	}
	// 有 Comfy Bridge 请求的预建任务交给 bridge 过期机制处理，不得提前失败退款。
	bridgeTask, _ := generationrepository.NewStore(store).GetTask("wf-image-bridge")
	if bridgeTask == nil || bridgeTask.Status != taskstate.TaskStatusQueued {
		t.Fatalf("bridge task = %+v", bridgeTask)
	}
	// 第二次补偿不得重复退款。
	again, err := svc.RecoverStalePreparedWorkflowTasks(context.Background(), time.Now().Add(-5*time.Minute))
	if err != nil || again != 0 {
		t.Fatalf("again=%d err=%v", again, err)
	}
}

func TestRecoverStalePreparedWorkflowTasksSkipsManyBridgeRequests(t *testing.T) {
	store := database.OpenTestDB(t)
	refunded := 0
	svc := New(store, Deps{
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, _ WorkflowBillingOutcome) error {
			refunded++
			return nil
		},
	})
	old := time.Now().Add(-10 * time.Minute).UTC()
	now := time.Now().UTC()
	for i := 0; i < 120; i++ {
		id := fmt.Sprintf("wf-bridge-starve-%03d", i)
		if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{
			ID: id, UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderComfyUI,
			Status: taskstate.TaskStatusQueued, BillingOrderID: "order-" + id, CreatedAt: old, UpdatedAt: old,
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.Create(&workflowsmodel.ComfyBridgeRequest{
			ID: "req-" + id, BridgeID: "bridge-1", OwnerScope: "system", OwnerID: "system",
			TaskID: id, Kind: "image", Status: "pending", PayloadJSON: `{}`,
			ExpiresAt: now.Add(time.Hour), CreatedAt: old, UpdatedAt: old,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{
		ID: "wf-image-stale-after-bridge", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: taskstate.TaskStatusQueued, BillingOrderID: "order-stale-after-bridge", Model: "wf-model",
		InputJSON: `{"_exec":{"channelId":"ch-1"}}`, CreatedAt: old.Add(time.Second), UpdatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}

	recovered, err := svc.RecoverStalePreparedWorkflowTasks(context.Background(), time.Now().Add(-5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if recovered != 1 || refunded != 1 {
		t.Fatalf("recovered=%d refunded=%d, want 1/1", recovered, refunded)
	}
	stale, _ := generationrepository.NewStore(store).GetTask("wf-image-stale-after-bridge")
	if stale == nil || stale.Status != taskstate.TaskStatusFailed {
		t.Fatalf("stale task=%+v", stale)
	}
	bridgeTask, _ := generationrepository.NewStore(store).GetTask("wf-bridge-starve-000")
	if bridgeTask == nil || bridgeTask.Status != taskstate.TaskStatusQueued {
		t.Fatalf("bridge task=%+v", bridgeTask)
	}
}
