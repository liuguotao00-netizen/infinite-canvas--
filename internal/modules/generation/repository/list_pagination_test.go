package repository

import (
	"fmt"
	"strings"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestListUserTasksFilteredProjectIdPaginationAndIndex(t *testing.T) {
	db := database.OpenTestDB(t)
	store := NewStore(db)
	base := time.Now().UTC().Add(-time.Duration(1000) * time.Minute)
	rows := make([]generationdto.Task, 0, 260)
	for i := 0; i < 260; i++ {
		projectID := "project-a"
		if i%2 == 1 {
			projectID = "project-b"
		}
		rows = append(rows, generationdto.Task{
			ID:        fmt.Sprintf("task-%03d", i),
			UserID:    "user-1",
			ProjectID: projectID,
			Type:      "canvas_image",
			Source:    "canvas",
			Status:    taskstate.TaskStatusSucceeded,
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
			UpdatedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	if err := db.CreateInBatches(rows, 50).Error; err != nil {
		t.Fatalf("seed tasks: %v", err)
	}
	// 其他用户任务不得混入。
	if err := db.Create(&generationdto.Task{
		ID: "task-other-user", UserID: "user-2", ProjectID: "project-a", Type: "canvas_image",
		Status: taskstate.TaskStatusSucceeded, CreatedAt: base, UpdatedAt: base,
	}).Error; err != nil {
		t.Fatal(err)
	}

	page1, err := store.ListUserTasksFiltered("user-1", []string{"canvas_image"}, []string{"canvas"}, nil, "project-a", 0, 25)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1) != 25 {
		t.Fatalf("page1 len = %d, want 25", len(page1))
	}
	for _, row := range page1 {
		if row.UserID != "user-1" || row.ProjectID != "project-a" || row.Source != "canvas" {
			t.Fatalf("unexpected filtered row = %#v", row)
		}
	}
	// 按 created_at desc 排序：project-a 最新条为 task-258。
	if page1[0].ID != "task-258" {
		t.Fatalf("page1 first = %s, want task-258", page1[0].ID)
	}
	page2, err := store.ListUserTasksFiltered("user-1", []string{"canvas_image"}, []string{"canvas"}, nil, "project-a", 25, 25)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 25 || page2[0].ID != page1[len(page1)-1].ID {
		// 分页边界不得重复同一条记录。
		for _, first := range page1 {
			for _, second := range page2 {
				if first.ID == second.ID {
					t.Fatalf("pagination duplicated task %s", first.ID)
				}
			}
		}
	}
	if err := db.Create(&generationdto.Task{
		ID: "task-empty-source", UserID: "user-1", ProjectID: "project-a", Type: "canvas_image",
		Source: "", Status: taskstate.TaskStatusSucceeded, CreatedAt: base.Add(2000 * time.Minute), UpdatedAt: base,
	}).Error; err != nil {
		t.Fatal(err)
	}
	filtered, err := store.ListUserTasksFiltered("user-1", []string{"canvas_image"}, []string{"canvas"}, nil, "project-a", 0, 300)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range filtered {
		if row.ID == "task-empty-source" {
			t.Fatal("empty-source legacy task must not pass source filter")
		}
	}

	// projectId 过滤必须下推到 SQL，且任务表存在 (user_id, project_id, created_at) 复合索引。
	var indexNames []string
	if err := db.Raw("SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='tasks' AND name='idx_tasks_user_project_created'").Scan(&indexNames).Error; err != nil {
		t.Fatal(err)
	}
	if len(indexNames) != 1 || indexNames[0] != "idx_tasks_user_project_created" {
		t.Fatalf("missing task project index: %#v", indexNames)
	}
	var planRows []struct {
		Detail string `gorm:"column:detail"`
	}
	if err := db.Raw("EXPLAIN QUERY PLAN SELECT * FROM tasks WHERE user_id = ? AND project_id = ? ORDER BY created_at DESC LIMIT 20", "user-1", "project-a").Scan(&planRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(planRows) == 0 {
		t.Fatal("expected explain query plan rows")
	}

	// status 过滤同样必须下推到 SQL，并命中 (user_id, status, created_at) 复合索引。
	var statusIndexNames []string
	if err := db.Raw("SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='tasks' AND name='idx_tasks_user_status_created'").Scan(&statusIndexNames).Error; err != nil {
		t.Fatal(err)
	}
	if len(statusIndexNames) != 1 || statusIndexNames[0] != "idx_tasks_user_status_created" {
		t.Fatalf("missing task status index: %#v", statusIndexNames)
	}
	// 种子任务初始均为 succeeded；补一条进行中与一条失败任务验证状态过滤下推。
	if err := db.Create(&generationdto.Task{
		ID: "task-queued", UserID: "user-1", ProjectID: "project-a", Type: "canvas_image", Source: "canvas",
		Status: taskstate.TaskStatusQueued, CreatedAt: base.Add(1500 * time.Minute), UpdatedAt: base,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&generationdto.Task{
		ID: "task-failed-status", UserID: "user-1", ProjectID: "project-a", Type: "canvas_image", Source: "canvas",
		Status: taskstate.TaskStatusFailed, CreatedAt: base.Add(3000 * time.Minute), UpdatedAt: base,
	}).Error; err != nil {
		t.Fatal(err)
	}
	activeRows, err := store.ListUserTasksFiltered("user-1", []string{"canvas_image"}, []string{"canvas"}, []string{"queued", "running"}, "project-a", 0, 25)
	if err != nil {
		t.Fatal(err)
	}
	if len(activeRows) != 1 || activeRows[0].ID != "task-queued" {
		t.Fatalf("active status rows = %+v", activeRows)
	}
	failedRows, err := store.ListUserTasksFiltered("user-1", nil, nil, []string{"failed"}, "project-a", 0, 25)
	if err != nil {
		t.Fatal(err)
	}
	if len(failedRows) != 1 || failedRows[0].ID != "task-failed-status" {
		t.Fatalf("failed status rows = %+v", failedRows)
	}
	var statusPlanRows []struct {
		Detail string `gorm:"column:detail"`
	}
	if err := db.Raw("EXPLAIN QUERY PLAN SELECT * FROM tasks WHERE user_id = ? AND status IN (?, ?) ORDER BY created_at DESC LIMIT 20", "user-1", "queued", "running").Scan(&statusPlanRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(statusPlanRows) == 0 {
		t.Fatal("expected status explain query plan rows")
	}
	usedIndex := false
	for _, row := range statusPlanRows {
		if strings.Contains(row.Detail, "USING INDEX") && strings.Contains(row.Detail, "user_id") {
			usedIndex = true
		}
		if strings.Contains(row.Detail, "SCAN tasks") && !strings.Contains(row.Detail, "USING") {
			t.Fatalf("status query must not full-scan tasks, plan=%+v", statusPlanRows)
		}
	}
	if !usedIndex {
		t.Fatalf("status query must use a user_id index, plan=%+v", statusPlanRows)
	}
}

func BenchmarkListUserTasksFiltered(b *testing.B) {
	db := database.OpenTestDB(b)
	store := NewStore(db)
	base := time.Now().UTC().Add(-time.Hour)
	rows := make([]generationdto.Task, 0, 1000)
	for i := 0; i < 1000; i++ {
		rows = append(rows, generationdto.Task{
			ID: fmt.Sprintf("bench-%04d", i), UserID: "bench-user", ProjectID: fmt.Sprintf("p-%d", i%10),
			Type: "canvas_image", Source: "canvas", Status: taskstate.TaskStatusSucceeded,
			CreatedAt: base.Add(time.Duration(i) * time.Second), UpdatedAt: base,
		})
	}
	if err := db.CreateInBatches(rows, 200).Error; err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := store.ListUserTasksFiltered("bench-user", []string{"canvas_image"}, []string{"canvas"}, nil, "p-3", 20, 50); err != nil {
			b.Fatal(err)
		}
	}
}
