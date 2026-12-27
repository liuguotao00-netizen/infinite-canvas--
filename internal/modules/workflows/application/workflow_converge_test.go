package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm/clause"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// TestClaimDueWorkflowTasksUsesTxSkipLockedAndAdvancesLease 验证工作流到期巡检在单事务内通过
// FOR UPDATE SKIP LOCKED 认领任务、推进 lease_owner/lease_expires_at/next_poll_at，
// 跳过外部行锁并保证多实例并发认领互斥。
func TestClaimDueWorkflowTasksUsesTxSkipLockedAndAdvancesLease(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	seed := func(id string) {
		t.Helper()
		if err := generationrepository.NewStore(db).CreateTask(&generationdto.Task{
			ID: id, UserID: "u-wf-claim", ExecutionKind: generationdto.ExecutionKindWorkflow,
			Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
			Status: taskstate.TaskStatusRunning, ProviderRequestID: "up-" + id,
			BillingOrderID: "bo-" + id, Model: "wf-m", CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	seed("wf-due-1")
	seed("wf-due-2")

	// 另起连接持有 wf-due-2 的行锁，验证单事务 SKIP LOCKED 跳过已锁行且不阻塞。
	holderTx := db.Begin()
	if holderTx.Error != nil {
		t.Fatal(holderTx.Error)
	}
	defer holderTx.Rollback()
	var lockedID string
	if err := holderTx.Table("tasks").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", "wf-due-2").Pluck("id", &lockedID).Error; err != nil || lockedID != "wf-due-2" {
		t.Fatalf("lock wf-due-2 id=%q err=%v", lockedID, err)
	}

	claimedA, err := generationsvc.ClaimDueWorkflowTasks(db, "wf-worker-a", 30*time.Second, 5*time.Second, now, 50)
	if err != nil {
		t.Fatalf("claim worker-a: %v", err)
	}
	if len(claimedA) != 1 || claimedA[0].ID != "wf-due-1" {
		t.Fatalf("worker-a claimed=%+v, want only wf-due-1", claimedA)
	}
	if claimedA[0].LeaseOwner != "wf-worker-a" || claimedA[0].LeaseExpiresAt == nil || claimedA[0].NextPollAt == nil {
		t.Fatalf("claimed row must advance lease and next_poll_at: %+v", claimedA[0])
	}
	stored, err := generationrepository.NewStore(db).GetTask("wf-due-1")
	if err != nil || stored == nil {
		t.Fatalf("reload wf-due-1: %v", err)
	}
	if stored.LeaseOwner != "wf-worker-a" || stored.LeaseExpiresAt == nil || stored.NextPollAt == nil || !stored.NextPollAt.After(now) {
		t.Fatalf("persisted lease/next_poll_at missing: %+v", stored)
	}

	// 另一实例在租约和下次轮询时间未到期前并发认领必须拿到 0 条。
	claimedB, err := generationsvc.ClaimDueWorkflowTasks(db, "wf-worker-b", 30*time.Second, 5*time.Second, now.Add(time.Second), 50)
	if err != nil {
		t.Fatalf("claim worker-b: %v", err)
	}
	if len(claimedB) != 0 {
		t.Fatalf("worker-b must not duplicate claimed task, got %d", len(claimedB))
	}

	// 释放 wf-due-2 的行锁后，worker-b 可以正常认领 wf-due-2。
	if err := holderTx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	claimedAfterUnlock, err := generationsvc.ClaimDueWorkflowTasks(db, "wf-worker-b", 30*time.Second, 5*time.Second, now.Add(2*time.Second), 50)
	if err != nil {
		t.Fatalf("claim after unlock: %v", err)
	}
	if len(claimedAfterUnlock) != 1 || claimedAfterUnlock[0].ID != "wf-due-2" {
		t.Fatalf("after unlock claimed=%+v, want only wf-due-2", claimedAfterUnlock)
	}

	// 端到端验证 ConvergeDueWorkflowTasks 在单事务认领并提交租约后执行回查。
	seed("wf-due-e2e")
	svc := New(db, Deps{})
	if err := svc.ConvergeDueWorkflowTasks(context.Background()); err != nil {
		t.Fatalf("ConvergeDueWorkflowTasks err=%v", err)
	}
	e2eTask, err := generationrepository.NewStore(db).GetTask("wf-due-e2e")
	if err != nil || e2eTask == nil {
		t.Fatalf("reload wf-due-e2e: %v", err)
	}
	if e2eTask.LeaseOwner == "" || e2eTask.LeaseExpiresAt == nil || e2eTask.NextPollAt == nil {
		t.Fatalf("ConvergeDueWorkflowTasks must persist claim lease/next_poll_at: %+v", e2eTask)
	}
}
