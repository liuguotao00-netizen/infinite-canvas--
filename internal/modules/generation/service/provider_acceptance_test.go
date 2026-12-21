package service

import (
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestBindAcceptedProviderRequestWritesTaskAndBillingTogether(t *testing.T) {
	store := database.OpenTestDB(t)
	if _, err := billingrepository.NewStore(store).AddPoolAvailable("u1", billingdto.CreditPoolGeneral, 2000); err != nil {
		t.Fatal(err)
	}
	order := billingdto.BillingOrder{
		ID: "bo-bind", UserID: "u1", IdempotencyKey: "bind-1", RequestHash: "bind-1",
		ReservedAmountMicrocredits: 1000, Status: billingdto.BillingStatusReserved,
		BillingAccountID: billingdto.PersonalAccountID("u1"), MultiplierBasisPoints: 10_000, ModelKey: "m1",
	}
	saved, err := billingrepository.NewStore(store).ReserveBillingOrder(&order)
	if err != nil {
		t.Fatal(err)
	}
	if err := billingsvc.MarkBillingRunning(store, saved.ID, ""); err != nil {
		t.Fatal(err)
	}
	task := generationdto.Task{ID: "task-bind", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning, BillingOrderID: saved.ID}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := BindAcceptedProviderRequest(store, task.ID, ""); err != nil {
		t.Fatal(err)
	}
	storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(saved.ID)
	if storedTask.ProviderRequestID != "" || storedOrder.ProviderRequestID != "" {
		t.Fatalf("empty id must not be forged: task=%q order=%q", storedTask.ProviderRequestID, storedOrder.ProviderRequestID)
	}
	if err := BindAcceptedProviderRequest(store, task.ID, "up-real-1"); err != nil {
		t.Fatal(err)
	}
	storedTask, _ = generationrepository.NewStore(store).GetTask(task.ID)
	storedOrder, _ = billingrepository.NewStore(store).GetBillingOrder(saved.ID)
	if storedTask.ProviderRequestID != "up-real-1" || storedOrder.ProviderRequestID != "up-real-1" {
		t.Fatalf("bind mismatch task=%q order=%q", storedTask.ProviderRequestID, storedOrder.ProviderRequestID)
	}
}
