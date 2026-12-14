package repository

import (
	"testing"
	"time"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
)

func TestAutoRefundableBillingOrdersSkipsDeliveredVideo(t *testing.T) {
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: ":memory:"}
	db, err := DB()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	user := model.User{ID: "u-refund", Username: "refund-user", Role: model.UserRoleUser, Status: model.UserStatusActive, CreatedAt: now}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	taskID := "task-failed-delivered"
	if err := db.Create(&model.Task{
		ID:         taskID,
		UserID:     user.ID,
		Type:       "video",
		Status:     model.TaskStatusFailed,
		ResultJSON: `{"url":"https://cdn.example/video.mp4","video_url":"https://cdn.example/video.mp4"}`,
		Error:      "upstream failed after delivery",
		CreatedAt:  time.Now().UTC(),
		UpdatedAt:  time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	orderID := "bo-no-auto"
	if err := db.Create(&model.BillingOrder{
		ID: orderID, UserID: user.ID, TaskID: taskID, Status: model.BillingStatusReserved,
		ReservedAmountMicrocredits: 1_000_000, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	items, err := AutoRefundableBillingOrders(10, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == orderID {
			t.Fatalf("delivered failed task should not be auto-refundable")
		}
	}
}
