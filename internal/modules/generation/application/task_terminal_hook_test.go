package application

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	taskstate "mfncanvas/internal/shared/taskstate"
	"mfncanvas/internal/testutil/testdb"
)

func TestHandleMediaRecoveryTerminalFailureNotifiesTaskTerminal(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()

	type terminalEvent struct {
		taskID string
		status taskstate.TaskStatus
	}
	var mu sync.Mutex
	var events []terminalEvent

	createRunningTask := func(id, owner, orderID string) *generationdto.Task {
		expires := now.Add(10 * time.Minute)
		task := &generationdto.Task{
			ID:             id,
			UserID:         "u-media-recovery",
			Type:           "canvas_video",
			Status:         taskstate.TaskStatusRunning,
			LeaseOwner:     owner,
			LeaseExpiresAt: &expires,
			BillingOrderID: orderID,
			CreatedAt:      now,
			UpdatedAt:      now,
			CreatedAtEpoch: now.Unix(),
		}
		if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
			t.Fatalf("create task %s: %v", id, err)
		}
		return task
	}

	// 1. 终态事务提交成功后，必须精确触发 OnTaskTerminal(taskID, failed)。
	svc := New(store, Deps{
		Billing: BillingDeps{
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, _ billingdto.TaskSettlementOutcome) error {
				return nil
			},
		},
		Runtime: RuntimeDeps{
			OnTaskTerminal: func(taskID string, status taskstate.TaskStatus) {
				mu.Lock()
				events = append(events, terminalEvent{taskID: taskID, status: status})
				mu.Unlock()
			},
		},
	})
	taskOK := createRunningTask("task-media-rec-ok", "worker-rec-1", "ord-rec-1")
	if err := svc.handleMediaRecoveryTerminalFailure(store, taskOK, "worker-rec-1", "下载上游结果失败", errors.New("boom")); err != nil {
		t.Fatalf("handleMediaRecoveryTerminalFailure failed: %v", err)
	}
	mu.Lock()
	gotOK := append([]terminalEvent(nil), events...)
	events = nil
	mu.Unlock()
	if len(gotOK) != 1 || gotOK[0].taskID != taskOK.ID || gotOK[0].status != taskstate.TaskStatusFailed {
		t.Fatalf("expected 1 failed terminal callback for %s, got %+v", taskOK.ID, gotOK)
	}

	// 2. 终态事务内计费收敛失败回滚时，严禁触发假终态通知。
	rollbackErr := errors.New("billing finalize db failure")
	svcFail := New(store, Deps{
		Billing: BillingDeps{
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, _ billingdto.TaskSettlementOutcome) error {
				return rollbackErr
			},
		},
		Runtime: RuntimeDeps{
			OnTaskTerminal: func(taskID string, status taskstate.TaskStatus) {
				mu.Lock()
				events = append(events, terminalEvent{taskID: taskID, status: status})
				mu.Unlock()
			},
		},
	})
	taskRollback := createRunningTask("task-media-rec-rb", "worker-rec-2", "ord-rec-2")
	if err := svcFail.handleMediaRecoveryTerminalFailure(store, taskRollback, "worker-rec-2", "保存失败", errors.New("io err")); !errors.Is(err, rollbackErr) {
		t.Fatalf("expected rollbackErr, got %v", err)
	}
	mu.Lock()
	gotRB := append([]terminalEvent(nil), events...)
	mu.Unlock()
	if len(gotRB) != 0 {
		t.Fatalf("rolled back transaction must not emit OnTaskTerminal, got %+v", gotRB)
	}
}

func TestActiveMediaTaskCountUsesExactIndexCount(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := generationrepository.NewStore(store)
	now := time.Now().UTC()
	userID := "u-active-count"

	fixtures := []generationdto.Task{
		{ID: "t-img-q", UserID: userID, Type: "canvas_image", Status: taskstate.TaskStatusQueued, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "t-vid-r", UserID: userID, Type: "canvas_video", Status: taskstate.TaskStatusRunning, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "t-aud-q", UserID: userID, Type: "canvas_audio", Status: taskstate.TaskStatusQueued, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "t-v-r", UserID: userID, Type: "video", Status: taskstate.TaskStatusRunning, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		// 下列任务不应计入在途媒体数：文本任务、已终态任务、其他用户任务。
		{ID: "t-txt-r", UserID: userID, Type: "canvas_text", Status: taskstate.TaskStatusRunning, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "t-img-ok", UserID: userID, Type: "canvas_image", Status: taskstate.TaskStatusSucceeded, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "t-img-fail", UserID: userID, Type: "canvas_image", Status: taskstate.TaskStatusFailed, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "t-other-u", UserID: "u-other", Type: "canvas_image", Status: taskstate.TaskStatusRunning, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
	}
	for i := range fixtures {
		if err := repo.CreateTask(&fixtures[i]); err != nil {
			t.Fatalf("create fixture %s: %v", fixtures[i].ID, err)
		}
	}

	svc := New(store, Deps{})
	count, err := svc.ActiveMediaTaskCount(context.Background(), userID)
	if err != nil {
		t.Fatalf("ActiveMediaTaskCount failed: %v", err)
	}
	if count != 4 {
		t.Fatalf("ActiveMediaTaskCount = %d, want 4", count)
	}
	zeroCount, err := svc.ActiveMediaTaskCount(context.Background(), " ")
	if err != nil || zeroCount != 0 {
		t.Fatalf("blank user ActiveMediaTaskCount = (%d, %v), want (0, nil)", zeroCount, err)
	}
}
