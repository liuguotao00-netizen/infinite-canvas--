package repository

import (
	"context"
	"mfncanvas/internal/testutil/testdb"

	generationdto "mfncanvas/internal/modules/generation/dto"

	taskstate "mfncanvas/internal/shared/taskstate"
	"testing"
	"time"
)

func TestSumUserTaskBytesUsesStorageBytesColumn(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))

	now := time.Now().UTC()
	userID := "user-task-bytes"
	task := generationdto.Task{
		ID:             "task-bytes-1",
		UserID:         userID,
		Type:           "canvas_image",
		Status:         taskstate.TaskStatusQueued,
		Prompt:         "hello",
		ResultJSON:     `{"url":"x"}`,
		CreatedAt:      now,
		UpdatedAt:      now,
		CreatedAtEpoch: now.Unix(),
	}
	if err := store.CreateTask(&task); err != nil {
		t.Fatalf("create task: %v", err)
	}
	stored, err := store.GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatalf("get task: %v", err)
	}
	total, err := store.SumUserTaskBytes(userID)
	if err != nil {
		t.Fatalf("sum: %v", err)
	}
	if total != stored.StorageBytes {
		t.Fatalf("expected %d got %d", stored.StorageBytes, total)
	}
	claimed, err := store.ClaimNextTask("worker-bytes", time.Minute)
	if err != nil || claimed == nil || claimed.ID != stored.ID {
		t.Fatalf("claim task: claimed=%+v err=%v", claimed, err)
	}
	if err := store.MarkTaskSucceeded(stored.ID, "worker-bytes", `{"url":"updated-longer-value"}`, "", 100); err != nil {
		t.Fatalf("mark task succeeded: %v", err)
	}
	after, err := store.SumUserTaskBytes(userID)
	if err != nil {
		t.Fatalf("sum after: %v", err)
	}
	if after <= total {
		t.Fatalf("expected storage bytes to grow after result update: before=%d after=%d", total, after)
	}
}

func TestSumUserTaskBytesCountsUTF8BytesInSQLite(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))

	db := store.DB()
	var err error
	now := time.Now().UTC()
	userID := "user-task-utf8-bytes"
	task := generationdto.Task{
		ID: "task-utf8-bytes", UserID: userID, Type: "canvas_image", Status: taskstate.TaskStatusQueued,
		Prompt: "中文提示词", ResultJSON: `{"text":"画布"}`, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix(),
	}
	if err := store.CreateTask(&task); err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := recomputeTaskStorageBytes(db, task.ID); err != nil {
		t.Fatalf("recompute: %v", err)
	}
	stored, err := store.GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatalf("get task: %v", err)
	}
	want := int64(len(task.Prompt) + len(task.InputJSON) + len(task.ResultJSON) + len(task.Error) + len(task.TextDraft))
	if stored.StorageBytes != want {
		t.Fatalf("sqlite storage bytes should count UTF-8 bytes: got %d want %d", stored.StorageBytes, want)
	}
}

func TestCountUserTasksByTypesAndStatuses(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	now := time.Now().UTC()
	userID := "user-count-idx"

	rows := []generationdto.Task{
		{ID: "c-1", UserID: userID, Type: "canvas_image", Status: taskstate.TaskStatusQueued, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "c-2", UserID: userID, Type: "canvas_video", Status: taskstate.TaskStatusRunning, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "c-3", UserID: userID, Type: "canvas_audio", Status: taskstate.TaskStatusRunning, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "c-4", UserID: userID, Type: "canvas_text", Status: taskstate.TaskStatusRunning, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "c-5", UserID: userID, Type: "canvas_image", Status: taskstate.TaskStatusSucceeded, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
		{ID: "c-6", UserID: "other-user", Type: "canvas_image", Status: taskstate.TaskStatusQueued, CreatedAt: now, UpdatedAt: now, CreatedAtEpoch: now.Unix()},
	}
	for i := range rows {
		if err := store.CreateTask(&rows[i]); err != nil {
			t.Fatalf("create task %s: %v", rows[i].ID, err)
		}
	}

	mediaTypes := []string{"canvas_image", "canvas_video", "video", "canvas_audio"}
	activeStatuses := []string{string(taskstate.TaskStatusQueued), string(taskstate.TaskStatusRunning)}
	got, err := store.CountUserTasksByTypesAndStatuses(context.Background(), userID, mediaTypes, activeStatuses)
	if err != nil {
		t.Fatalf("CountUserTasksByTypesAndStatuses err=%v", err)
	}
	if got != 3 {
		t.Fatalf("got count=%d, want 3", got)
	}

	allRunning, err := store.CountUserTasksByTypesAndStatuses(context.Background(), userID, nil, []string{string(taskstate.TaskStatusRunning)})
	if err != nil || allRunning != 3 {
		t.Fatalf("allRunning=(%d, %v), want (3, nil)", allRunning, err)
	}

	emptyUser, err := store.CountUserTasksByTypesAndStatuses(context.Background(), " ", mediaTypes, activeStatuses)
	if err != nil || emptyUser != 0 {
		t.Fatalf("emptyUser=(%d, %v), want (0, nil)", emptyUser, err)
	}
}
