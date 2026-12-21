package service

import (
	"testing"
	"time"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"mfncanvas/internal/platform/database"
)

func TestActiveComfyBridgeRequestTaskIDsSubquery(t *testing.T) {
	db := database.OpenTestDB(t)
	now := time.Now().UTC()
	if err := db.Create(&workflowsmodel.ComfyBridgeRequest{
		ID: "req-1", BridgeID: "bridge-1", OwnerScope: "system", OwnerID: "system",
		TaskID: "task-bridge", Kind: "image", Status: "succeeded", PayloadJSON: `{}`,
		ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := ActiveComfyBridgeRequestTaskIDsSubquery(db).Pluck("task_id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "task-bridge" {
		t.Fatalf("ids=%v", ids)
	}
}
