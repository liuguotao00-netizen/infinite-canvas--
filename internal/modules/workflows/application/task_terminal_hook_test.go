package application

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	taskstate "mfncanvas/internal/shared/taskstate"
	"mfncanvas/internal/testutil/testdb"
)

func TestWorkflowTerminalPathsNotifyOnTaskTerminal(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()

	type terminalEvent struct {
		taskID string
		status taskstate.TaskStatus
	}
	var mu sync.Mutex
	var events []terminalEvent
	drain := func() []terminalEvent {
		mu.Lock()
		defer mu.Unlock()
		out := append([]terminalEvent(nil), events...)
		events = nil
		return out
	}

	svc := New(store, Deps{
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, _ WorkflowBillingOutcome) error {
			return nil
		},
		StoreTaskResultMedia: func(_ context.Context, _ *gorm.DB, _ generationsvc.WorkflowTaskRecord, _ string, _ []byte, _ generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
			return generationsvc.StoredResultRef{
				Url:        "/api/resources/res-wf-1/file",
				StorageKey: "resource:res-wf-1",
				MimeType:   "image/png",
				Bytes:      16,
			}, nil
		},
	})
	// 先按值拷贝 Service（模拟 handler / bootstrap 提前持有副本），再通过 SetOnTaskTerminal 迟绑定。
	copiedSvc := svc
	svc.SetOnTaskTerminal(func(taskID string, status taskstate.TaskStatus) {
		mu.Lock()
		events = append(events, terminalEvent{taskID: taskID, status: status})
		mu.Unlock()
	})

	repo := generationrepository.NewStore(store)

	// 1. workflow_task_store.go: finishWorkflowTaskWithReview（包含 RunningHub 传 captures=[nil] 的路径）。
	wfFailTask := generationdto.Task{
		ID: "wf-term-fail", UserID: "u1", Type: "canvas_image", ExecutionKind: "workflow",
		Provider: taskstate.WorkflowProviderRunningHub, Status: taskstate.TaskStatusRunning,
		BillingOrderID: "ord-wf-1", CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix(),
	}
	if err := repo.CreateTask(&wfFailTask); err != nil {
		t.Fatal(err)
	}
	if err := copiedSvc.finishWorkflowTaskWithReview(context.Background(), store, wfFailTask.ID, "failed", nil, "上游执行失败", failureConfirmed, nil); err != nil {
		t.Fatalf("finishWorkflowTaskWithReview(failed, nil capture) err=%v", err)
	}
	got := drain()
	if len(got) != 1 || got[0] != (terminalEvent{taskID: wfFailTask.ID, status: taskstate.TaskStatusFailed}) {
		t.Fatalf("finishWorkflowTaskWithReview failed callback = %+v, want [%s:failed]", got, wfFailTask.ID)
	}

	// 成功路径（使用已有站内持久化资源 URL，跳过外网下载并验证 succeeded 通知）。
	wfOKTask := generationdto.Task{
		ID: "wf-term-ok", UserID: "u1", Type: "canvas_image", ExecutionKind: "workflow",
		Provider: taskstate.WorkflowProviderComfyUI, Status: taskstate.TaskStatusRunning,
		BillingOrderID: "ord-wf-2", CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix(),
	}
	if err := repo.CreateTask(&wfOKTask); err != nil {
		t.Fatal(err)
	}
	if err := copiedSvc.finishWorkflowTask(context.Background(), store, wfOKTask.ID, "completed", []string{"/api/resources/res-wf-ok/file"}, ""); err != nil {
		t.Fatalf("finishWorkflowTask(completed) err=%v", err)
	}
	got = drain()
	if len(got) != 1 || got[0] != (terminalEvent{taskID: wfOKTask.ID, status: taskstate.TaskStatusSucceeded}) {
		t.Fatalf("finishWorkflowTask succeeded callback = %+v, want [%s:succeeded]", got, wfOKTask.ID)
	}

	// 2. workflow_task.go: RecoverStalePreparedWorkflowTasks 补偿失败触发 OnTaskTerminal。
	old := now.Add(-15 * time.Minute)
	staleTask := generationdto.Task{
		ID: "wf-term-stale", UserID: "u1", Type: "canvas_video", ExecutionKind: "workflow",
		Provider: taskstate.WorkflowProviderRunningHub, Status: taskstate.TaskStatusQueued,
		BillingOrderID: "ord-wf-3", CreatedAt: old, UpdatedAt: old, CreatedAtEpoch: old.Unix(),
	}
	if err := repo.CreateTask(&staleTask); err != nil {
		t.Fatal(err)
	}
	recovered, err := copiedSvc.RecoverStalePreparedWorkflowTasks(context.Background(), now.Add(-5*time.Minute))
	if err != nil || recovered != 1 {
		t.Fatalf("RecoverStalePreparedWorkflowTasks = (%d, %v), want (1, nil)", recovered, err)
	}
	got = drain()
	if len(got) != 1 || got[0] != (terminalEvent{taskID: staleTask.ID, status: taskstate.TaskStatusFailed}) {
		t.Fatalf("RecoverStalePreparedWorkflowTasks callback = %+v, want [%s:failed]", got, staleTask.ID)
	}

	// 3. workflow_agent.go: finishAgentDraft 成功终态触发 OnTaskTerminal。
	draftTask := &generationdto.Task{
		ID: "draft-term-1", UserID: "u1", Type: "canvas_text",
		ExecutionKind: generationdto.ExecutionKindAgentDraft, Status: taskstate.TaskStatusQueued,
		Model: "gpt-4o-mini", CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix(),
	}
	if err := repo.CreateTask(draftTask); err != nil {
		t.Fatal(err)
	}
	claimed, err := generationsvc.ClaimAgentDraftExecution(store, draftTask.ID, agentDraftLeaseOwner(draftTask.ID), time.Minute)
	if err != nil || !claimed {
		t.Fatalf("ClaimAgentDraftExecution = (%v, %v)", claimed, err)
	}
	if err := copiedSvc.finishAgentDraft(store, draftTask, nil, "succeeded", `{"draft":{}}`, "", false, "", nil); err != nil {
		t.Fatalf("finishAgentDraft failed: %v", err)
	}
	got = drain()
	if len(got) != 1 || got[0] != (terminalEvent{taskID: draftTask.ID, status: taskstate.TaskStatusSucceeded}) {
		t.Fatalf("finishAgentDraft callback = %+v, want [%s:succeeded]", got, draftTask.ID)
	}

	// 4. 事务回滚时严禁发出 OnTaskTerminal。
	rollbackErr := errors.New("tx rollback")
	failSvc := New(store, Deps{
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, _ WorkflowBillingOutcome) error {
			return rollbackErr
		},
		OnTaskTerminal: func(taskID string, status taskstate.TaskStatus) {
			mu.Lock()
			events = append(events, terminalEvent{taskID: taskID, status: status})
			mu.Unlock()
		},
	})
	wfRollbackTask := generationdto.Task{
		ID: "wf-term-rb", UserID: "u1", Type: "canvas_image", ExecutionKind: "workflow",
		Provider: taskstate.WorkflowProviderRunningHub, Status: taskstate.TaskStatusRunning,
		BillingOrderID: "ord-wf-rb", CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix(),
	}
	if err := repo.CreateTask(&wfRollbackTask); err != nil {
		t.Fatal(err)
	}
	if err := failSvc.finishWorkflowTaskWithReview(context.Background(), store, wfRollbackTask.ID, "failed", nil, "err", failureConfirmed); !errors.Is(err, rollbackErr) {
		t.Fatalf("expected rollbackErr, got %v", err)
	}
	if got := drain(); len(got) != 0 {
		t.Fatalf("rolled back workflow tx must not emit OnTaskTerminal, got %+v", got)
	}
}
