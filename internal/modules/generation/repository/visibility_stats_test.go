package repository

import (
	"testing"
	"time"

	billingrepository "mfncanvas/internal/modules/billing/repository"
	generationdto "mfncanvas/internal/modules/generation/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestAnalyticsAndActivityExcludeHiddenAndDrafts(t *testing.T) {
	store := NewStore(database.OpenTestDB(t))
	now := time.Now().UTC()
	hiddenAt := now
	rows := []generationdto.Task{
		{ID: "vis-text", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded, CreatedAt: now},
		{ID: "hid-text", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded, CreatedAt: now, UserHiddenAt: &hiddenAt},
		{ID: "draft-text", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded, ExecutionKind: generationdto.ExecutionKindAgentDraft, CreatedAt: now},
		{ID: "vis-image", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded, CreatedAt: now},
	}
	for i := range rows {
		if err := store.CreateTask(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	page, err := store.AnalyticsTasksPage(logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)}, time.Time{}, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 {
		t.Fatalf("analytics page=%+v", page)
	}
	counts, err := store.ActivityCounts([]string{"u1"}, now.Add(-time.Hour), now.Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	if counts["u1"] != 1 {
		t.Fatalf("activity counts=%v", counts)
	}
	candidates, err := store.ListBillingReconcileCandidates(billingrepository.OpenReconcileBillingOrderIDs(store.DB()), nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	_ = candidates
}

func TestGenerationHistoryHidesHiddenAndDraftTasks(t *testing.T) {
	db := database.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now()
	hiddenAt := now
	if err := store.CreateTask(&generationdto.Task{ID: "img-vis", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateTask(&generationdto.Task{ID: "img-hid", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded, UserHiddenAt: &hiddenAt}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertImageGenerationLogs("u1", []generationdto.ImageGenerationLog{
		{ID: "log-vis", TaskID: "img-vis", Status: "成功", CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)},
		{ID: "log-hid", TaskID: "img-hid", Status: "成功", CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)},
		{ID: "log-free", TaskID: "", Status: "成功", CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339)},
	}); err != nil {
		t.Fatal(err)
	}
	logs, err := store.ListImageGenerationLogs("u1", 20)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, item := range logs {
		got[item.ID] = true
	}
	if !got["log-vis"] || !got["log-free"] || got["log-hid"] {
		t.Fatalf("history=%v", got)
	}
}

func TestListStorageObjectReferencesReturnsQueryError(t *testing.T) {
	db := database.OpenTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(db).ListStorageObjectReferences("obj-1"); err == nil {
		t.Fatal("expected query error")
	}
}
