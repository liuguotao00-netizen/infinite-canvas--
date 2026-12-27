package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	generationmodel "mfncanvas/internal/modules/generation/model"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/kernel"
)

func TestCreateTaskRejectsInactiveAccountBeforeAnyTaskOrBillingSideEffect(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var guardErr error
	active := false
	svc := New(store, Deps{
		Identity: IdentityDeps{
			UserActive: func(*gorm.DB, string) (bool, error) { return active, guardErr },
		},
	})
	actor := Actor{ID: "u-disabled"}
	req := generationsvc.CreateTaskRequest{
		Type: "canvas_image", Operation: "image", Prompt: "停用账号不得建单",
		Input:  map[string]any{"mode": "image", "operation": "image", "prompt": "停用账号不得建单", "config": map[string]any{"channelId": "ch", "model": "img"}},
		Source: "canvas", SourceID: "p1", NodeID: "n1", ClientTaskID: "client-disabled", IdempotencyKey: "idem-disabled",
	}
	_, err := svc.CreateTask(context.Background(), actor, req)
	if err == nil {
		t.Fatal("inactive account must not create task")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != "account_disabled" {
		t.Fatalf("expected account_disabled, got %v", err)
	}
	var tasks, orders int64
	if err := store.Model(&generationmodel.Task{}).Where("user_id = ?", actor.ID).Count(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Table("billing_orders").Where("user_id = ?", actor.ID).Count(&orders).Error; err != nil {
		t.Fatal(err)
	}
	if tasks != 0 || orders != 0 {
		t.Fatalf("inactive account must leave zero task/order: tasks=%d orders=%d", tasks, orders)
	}

	guardErr = errors.New("user status unavailable")
	active = true
	_, err = svc.CreateTask(context.Background(), actor, req)
	if err == nil {
		t.Fatal("account status read failure must fail closed")
	}
	appErr = nil
	if !errors.As(err, &appErr) || appErr.Status != 503 {
		t.Fatalf("guard read failure should return 503, got %v", err)
	}
}

func TestEnsureActiveUserTxLocksAndFailsClosed(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	active := false
	lockErr := error(nil)
	svc := New(store, Deps{
		Identity: IdentityDeps{
			UserActive: func(*gorm.DB, string) (bool, error) { return true, nil },
			LockActiveUserTx: func(*gorm.DB, string) (bool, error) {
				return active, lockErr
			},
		},
	})
	if err := store.Transaction(func(tx *gorm.DB) error {
		return svc.ensureActiveUserTx(ctx, tx, "u-tx-guard")
	}); err == nil {
		t.Fatal("transaction account lock check must reject inactive account")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != "account_disabled" {
			t.Fatalf("expected account_disabled from tx guard, got %v", err)
		}
	}
	active = true
	lockErr = errors.New("row lock failed")
	if err := store.Transaction(func(tx *gorm.DB) error {
		return svc.ensureActiveUserTx(ctx, tx, "u-tx-guard")
	}); err == nil {
		t.Fatal("transaction account lock failure must fail closed")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 503 {
			t.Fatalf("expected 503 from tx guard failure, got %v", err)
		}
	}
}
