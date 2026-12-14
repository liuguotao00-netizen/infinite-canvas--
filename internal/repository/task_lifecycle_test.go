package repository

import (
	"errors"
	"testing"
	"time"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
)

func openTaskLifecycleDB(t *testing.T) {
	t.Helper()
	config.Cfg.StorageDriver = "sqlite"
	config.Cfg.DatabaseDSN = ":memory:"
	if _, err := DB(); err != nil {
		t.Fatal(err)
	}
}

func TestClaimTaskProviderCancellationOnlySucceedsOnce(t *testing.T) {
	openTaskLifecycleDB(t)
	task := &model.Task{ID: "p1-cancel-once", UserID: "user-p1", Status: model.TaskStatusCancelled, Type: "canvas_video"}
	if err := CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); !errors.Is(err, ErrTaskProviderCancellationConflict) {
		t.Fatalf("second claim err=%v", err)
	}
	stored, err := GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatal(err)
	}
	if stored.ProviderCancelStatus != model.ProviderCancelStatusRequested || stored.ProviderCancelAttempts != 1 {
		t.Fatalf("status=%s attempts=%d", stored.ProviderCancelStatus, stored.ProviderCancelAttempts)
	}
	past := time.Now().Add(-time.Second)
	if err := UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusRequested, "", &past, nil); err != nil {
		t.Fatal(err)
	}
	claimed, err := ClaimNextTaskProviderCancellation("worker-p1", time.Minute)
	if err != nil || claimed == nil || claimed.ID != task.ID {
		t.Fatalf("claimed=%v err=%v", claimed, err)
	}
	if claimed.ProviderCancelAttempts < 2 {
		t.Fatalf("attempts=%d", claimed.ProviderCancelAttempts)
	}
	again, err := ClaimNextTaskProviderCancellation("worker-p1b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if again != nil && again.ID == task.ID {
		t.Fatalf("lease did not fence second claim: %+v", again)
	}
}

func TestUpdateTaskTerminalDiagnosticRequiresLease(t *testing.T) {
	openTaskLifecycleDB(t)
	expires := time.Now().Add(time.Minute)
	task := &model.Task{
		ID: "p1-terminal", UserID: "user-p1", Status: model.TaskStatusRunning, Type: "canvas_image",
		LeaseOwner: "worker-p1", LeaseExpiresAt: &expires, RouteRun: 1,
	}
	if err := CreateTask(task); err != nil {
		t.Fatal(err)
	}
	task.Status = model.TaskStatusFailed
	task.Stage = "失败"
	task.Error = "上游失败"
	task.ExecutionDiagnosticJSON = `{"code":"provider_execution_failed"}`
	updated, err := UpdateTaskTerminalDiagnostic(task, time.Now())
	if err != nil || !updated {
		t.Fatalf("updated=%v err=%v", updated, err)
	}
	task.LeaseOwner = "worker-p1"
	updated, err = UpdateTaskTerminalDiagnostic(task, time.Now())
	if err != nil || updated {
		t.Fatalf("second updated=%v err=%v", updated, err)
	}
	stored, err := GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatal(err)
	}
	if stored.Status != model.TaskStatusFailed || stored.ExecutionDiagnosticJSON == "" || stored.LeaseOwner != "" {
		t.Fatalf("stored=%+v", stored)
	}
}

func TestSaveAndRequeueTaskMediaCheckpoint(t *testing.T) {
	openTaskLifecycleDB(t)
	expires := time.Now().Add(time.Minute)
	task := &model.Task{
		ID: "p1-media", UserID: "user-p1", Status: model.TaskStatusRunning, Type: "canvas_image",
		LeaseOwner: "worker-p1", LeaseExpiresAt: &expires, RouteRun: 2,
	}
	if err := CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := SaveTaskMediaCheckpoint(task, "cipher-1", "download"); err != nil {
		t.Fatal(err)
	}
	if task.MediaRecoveryJSON != "cipher-1" || task.MediaStage != "download" {
		t.Fatalf("checkpoint=%s stage=%s", task.MediaRecoveryJSON, task.MediaStage)
	}
	pending, err := TasksWithPendingMediaCheckpoint(time.Now().Add(-time.Minute), "", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range pending {
		if item.ID == task.ID && item.MediaRecoveryJSON == "cipher-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("pending=%+v", pending)
	}
	if err := MarkTaskFailed(task.ID, task.LeaseOwner, "下载结果失败"); err != nil {
		t.Fatal(err)
	}
	failed, err := GetTask(task.ID)
	if err != nil || failed == nil {
		t.Fatal(err)
	}
	if failed.MediaRecoveryJSON != "cipher-1" {
		t.Fatalf("checkpoint cleared on failure: %s", failed.MediaRecoveryJSON)
	}
	task.MediaRecoveryJSON = failed.MediaRecoveryJSON
	if err := RequeueTaskMediaRecovery(task, "cipher-2"); err != nil {
		t.Fatal(err)
	}
	requeued, err := GetTask(task.ID)
	if err != nil || requeued == nil {
		t.Fatal(err)
	}
	if requeued.Status != model.TaskStatusQueued || requeued.MediaRecoveryJSON != "cipher-2" || requeued.Error != "" {
		t.Fatalf("requeued=%+v", requeued)
	}
}
