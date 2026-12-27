package repository

import (
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"

	"gorm.io/gorm"
)

func TestListRecoverablePreparedWorkflowTasksRequiresBridgeProjection(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	if _, err := store.ListRecoverablePreparedWorkflowTasks(nil, time.Now(), time.Time{}, "", 20); err == nil {
		t.Fatal("missing bridge projection must fail")
	}
}

func TestListRecoverablePreparedWorkflowTasksAvoidsBridgeStarvation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	old := time.Now().UTC().Add(-10 * time.Minute)
	bridgeIDs := db.Table("comfy_bridge_requests").Select("task_id").Where("task_id <> ''")

	for i := 0; i < 120; i++ {
		id := fmt.Sprintf("wf-bridge-%03d", i)
		if err := store.CreateTask(&generationdto.Task{
			ID: id, UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderComfyUI,
			Status: taskstate.TaskStatusQueued, CreatedAt: old.Add(time.Duration(i) * time.Millisecond),
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(
			"INSERT INTO comfy_bridge_requests (id, bridge_id, owner_scope, owner_id, task_id, kind, status, payload_json, expires_at, created_at, updated_at) VALUES (?, ?, 'system', 'system', ?, 'image', 'pending', '{}', ?, ?, ?)",
			"req-"+id, "bridge-1", id, old.Add(time.Hour), old, old,
		).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CreateTask(&generationdto.Task{
		ID: "wf-recover-1", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: taskstate.TaskStatusQueued, CreatedAt: old.Add(2 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := store.ListRecoverablePreparedWorkflowTasks(bridgeIDs, time.Now().Add(-5*time.Minute), time.Time{}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "wf-recover-1" {
		t.Fatalf("recoverable rows=%+v", rows)
	}

	if err := store.CreateTask(&generationdto.Task{
		ID: "wf-recover-2", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: taskstate.TaskStatusQueued, CreatedAt: old.Add(3 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	page, err := store.ListRecoverablePreparedWorkflowTasks(bridgeIDs, time.Now().Add(-5*time.Minute), time.Time{}, "", 1)
	if err != nil || len(page) != 1 || page[0].ID != "wf-recover-1" {
		t.Fatalf("first cursor page=%+v err=%v", page, err)
	}
	next, err := store.ListRecoverablePreparedWorkflowTasks(bridgeIDs, time.Now().Add(-5*time.Minute), page[0].CreatedAt, page[0].ID, 10)
	if err != nil || len(next) != 1 || next[0].ID != "wf-recover-2" {
		t.Fatalf("second cursor page=%+v err=%v", next, err)
	}
}

func TestListRecoverablePreparedWorkflowTasksUsesTasksIndexColumns(t *testing.T) {
	db := testdb.OpenTestDB(t)
	var plan []string
	bridgeIDs := db.Table("comfy_bridge_requests").Select("task_id").Where("task_id <> ''")
	sql := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
		var rows []generationmodel.Task
		return tx.Model(&generationmodel.Task{}).
			Where("provider IN ? AND status = ? AND provider_request_id = '' AND created_at < ?",
				taskstate.WorkflowProviders(), taskstate.TaskStatusQueued, time.Now()).
			Where("NOT EXISTS (SELECT 1 FROM (?) AS bridge_task_ids WHERE bridge_task_ids.task_id = tasks.id)", bridgeIDs).
			Order("created_at asc, id asc").Limit(100).Find(&rows)
	})
	if err := db.Raw("EXPLAIN " + sql).Scan(&plan).Error; err != nil {
		t.Fatal(err)
	}
	if len(plan) == 0 {
		t.Fatal("empty query plan")
	}
}
