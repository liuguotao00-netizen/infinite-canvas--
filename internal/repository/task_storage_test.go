package repository

import (
	"testing"
	"time"

	"mfncanvas/internal/model"
)

func TestSumUserTaskBytesUsesStorageBytesColumn(t *testing.T) {
	openTaskLifecycleDB(t)
	now := time.Now().UTC()
	userID := "user-task-bytes"
	task := model.Task{
		ID:             "task-bytes-1",
		UserID:         userID,
		Type:           "canvas_image",
		Status:         model.TaskStatusQueued,
		Prompt:         "hello",
		ResultJSON:     `{"url":"x"}`,
		CreatedAt:      now,
		UpdatedAt:      now,
		CreatedAtEpoch: now.Unix(),
	}
	if err := CreateTask(&task); err != nil {
		t.Fatalf("create task: %v", err)
	}
	stored, err := GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatalf("get task: %v", err)
	}
	total, err := SumUserTaskBytes(userID)
	if err != nil {
		t.Fatalf("sum: %v", err)
	}
	if total != stored.StorageBytes {
		t.Fatalf("expected %d got %d", stored.StorageBytes, total)
	}
	stored.ResultJSON = `{"url":"updated-longer-value"}`
	if err := SaveTask(stored); err != nil {
		t.Fatalf("save task: %v", err)
	}
	after, err := SumUserTaskBytes(userID)
	if err != nil {
		t.Fatalf("sum after: %v", err)
	}
	if after <= total {
		t.Fatalf("expected storage bytes to grow after result update: before=%d after=%d", total, after)
	}
}