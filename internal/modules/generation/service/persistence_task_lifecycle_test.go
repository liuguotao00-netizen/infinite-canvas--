package service

import (
	"errors"
	generationrepository "mfncanvas/internal/modules/generation/repository"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/database"

	taskstate "mfncanvas/internal/shared/taskstate"
	"testing"
	"time"
)

func TestClaimTaskProviderCancellationOnlySucceedsOnce(t *testing.T) {
	store := database.OpenTestDB(t)

	task := &generationdto.Task{ID: "p1-cancel-once", UserID: "user-p1", Status: taskstate.TaskStatusCancelled, Type: "canvas_video"}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); !errors.Is(err, generationrepository.ErrTaskProviderCancellationConflict) {
		t.Fatalf("second claim err=%v", err)
	}
	stored, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatal(err)
	}
	if stored.ProviderCancelStatus != taskstate.ProviderCancelStatusRequested || stored.ProviderCancelAttempts != 1 {
		t.Fatalf("status=%s attempts=%d", stored.ProviderCancelStatus, stored.ProviderCancelAttempts)
	}
	past := time.Now().Add(-time.Second)
	if err := generationrepository.NewStore(store).UpdateTaskProviderCancellation(task.ID, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusRequested, "", &past, nil); err != nil {
		t.Fatal(err)
	}
	claimed, err := generationrepository.NewStore(store).ClaimNextTaskProviderCancellation("worker-p1", time.Minute)
	if err != nil || claimed == nil || claimed.ID != task.ID {
		t.Fatalf("claimed=%v err=%v", claimed, err)
	}
	if claimed.ProviderCancelAttempts < 2 {
		t.Fatalf("attempts=%d", claimed.ProviderCancelAttempts)
	}
	again, err := generationrepository.NewStore(store).ClaimNextTaskProviderCancellation("worker-p1b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if again != nil && again.ID == task.ID {
		t.Fatalf("lease did not fence second claim: %+v", again)
	}
}

func TestUpdateTaskTerminalDiagnosticRequiresLease(t *testing.T) {
	store := database.OpenTestDB(t)

	expires := time.Now().Add(time.Minute)
	task := &generationdto.Task{
		ID: "p1-terminal", UserID: "user-p1", Status: taskstate.TaskStatusRunning, Type: "canvas_image",
		LeaseOwner: "worker-p1", LeaseExpiresAt: &expires, RouteRun: 1,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	task.Status = taskstate.TaskStatusFailed
	task.Stage = "失败"
	task.Error = "上游失败"
	task.ExecutionDiagnosticJSON = `{"code":"provider_execution_failed"}`
	updated, err := generationrepository.NewStore(store).UpdateTaskTerminalDiagnostic(task, time.Now())
	if err != nil || !updated {
		t.Fatalf("updated=%v err=%v", updated, err)
	}
	task.LeaseOwner = "worker-p1"
	updated, err = generationrepository.NewStore(store).UpdateTaskTerminalDiagnostic(task, time.Now())
	if err != nil || updated {
		t.Fatalf("second updated=%v err=%v", updated, err)
	}
	stored, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatal(err)
	}
	if stored.Status != taskstate.TaskStatusFailed || stored.ExecutionDiagnosticJSON == "" || stored.LeaseOwner != "" {
		t.Fatalf("stored=%+v", stored)
	}
}

func TestSaveAndRequeueTaskMediaCheckpoint(t *testing.T) {
	store := database.OpenTestDB(t)

	expires := time.Now().Add(time.Minute)
	task := &generationdto.Task{
		ID: "p1-media", UserID: "user-p1", Status: taskstate.TaskStatusRunning, Type: "canvas_image",
		LeaseOwner: "worker-p1", LeaseExpiresAt: &expires, RouteRun: 2,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).SaveTaskMediaCheckpoint(task, "cipher-1", "download"); err != nil {
		t.Fatal(err)
	}
	if task.MediaRecoveryJSON != "cipher-1" || task.MediaStage != "download" {
		t.Fatalf("checkpoint=%s stage=%s", task.MediaRecoveryJSON, task.MediaStage)
	}
	pending, err := generationrepository.NewStore(store).TasksWithPendingMediaCheckpoint(time.Now().Add(-time.Minute), "", 10)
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
	if err := generationrepository.NewStore(store).MarkTaskFailed(task.ID, task.LeaseOwner, "下载结果失败"); err != nil {
		t.Fatal(err)
	}
	failed, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil || failed == nil {
		t.Fatal(err)
	}
	if failed.MediaRecoveryJSON != "cipher-1" {
		t.Fatalf("checkpoint cleared on failure: %s", failed.MediaRecoveryJSON)
	}
	task.MediaRecoveryJSON = failed.MediaRecoveryJSON
	if err := generationrepository.NewStore(store).RequeueTaskMediaRecovery(task, "cipher-2"); err != nil {
		t.Fatal(err)
	}
	requeued, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil || requeued == nil {
		t.Fatal(err)
	}
	if requeued.Status != taskstate.TaskStatusQueued || requeued.MediaRecoveryJSON != "cipher-2" || requeued.Error != "" {
		t.Fatalf("requeued=%+v", requeued)
	}
}
