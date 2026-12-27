package bootstrap

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestAutoRefundableBillingOrdersSkipsDeliveredVideo(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{ID: "u-refund", Username: "refund-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	taskID := "task-failed-delivered"
	if err := store.Create(&generationmodel.Task{
		ID: taskID, UserID: user.ID, Type: "video", Status: taskstate.TaskStatusFailed,
		ResultJSON: `{"url":"https://cdn.example/video.mp4"}`, Error: "upstream failed after delivery",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	orderID := "bo-no-auto"
	if err := store.Create(&billingmodel.BillingOrder{
		ID: orderID, UserID: user.ID, TaskID: taskID, Status: billingdto.BillingStatusReserved,
		ReservedAmountMicrocredits: 1_000_000, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	items, err := billingrepository.NewStore(store).AutoRefundableBillingOrders(generationrepository.FailedTaskIDs(store, true), 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == orderID {
			t.Fatalf("delivered failed task should not be auto-refundable")
		}
	}
}
