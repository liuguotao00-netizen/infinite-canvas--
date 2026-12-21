package repository

import (
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// TestClaimNextTaskSkipsWorkflowProviderTasks 验证统一生成 worker 不领取工作流域任务（由 workflows 提交/补偿）。
func TestClaimNextTaskSkipsWorkflowProviderTasks(t *testing.T) {
	db := database.OpenTestDB(t)
	store := NewStore(db)
	base := time.Now().UTC().Add(-time.Minute)
	workflowTask := &generationdto.Task{
		ID: "wf-task", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: taskstate.TaskStatusQueued, CreatedAt: base, UpdatedAt: base,
	}
	normalTask := &generationdto.Task{
		ID: "normal-task", UserID: "u1", Type: "canvas_image", Provider: "declarative-image",
		Status: taskstate.TaskStatusQueued, CreatedAt: base.Add(time.Second), UpdatedAt: base,
	}
	for _, task := range []*generationdto.Task{workflowTask, normalTask} {
		if err := store.CreateTask(task); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := store.ClaimNextTask("worker-1", TaskLease)
	if err != nil {
		t.Fatal(err)
	}
	if claimed == nil || claimed.ID != "normal-task" {
		t.Fatalf("claimed = %+v", claimed)
	}
	if _, err := store.ClaimNextTask("worker-2", TaskLease); err != nil {
		t.Fatal(err)
	}
	stillQueued, _ := store.GetTask("wf-task")
	if stillQueued == nil || stillQueued.Status != taskstate.TaskStatusQueued || stillQueued.LeaseOwner != "" {
		t.Fatalf("workflow task must stay queued: %+v", stillQueued)
	}
}
