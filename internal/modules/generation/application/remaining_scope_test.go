package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestCreateTaskMarksBillingRunningWithoutFakeProviderID(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var marked []string
	svc := New(store, Deps{
		Billing: BillingDeps{
			MarkBillingRunning: func(_ *gorm.DB, orderID, providerRequestID string) error {
				marked = append(marked, orderID+"|"+providerRequestID)
				return nil
			},
			UpdateBillingOrderTaskID: func(*gorm.DB, string, string) error { return nil },
		},
	})
	task, err := svc.enqueueUnifiedGenerationTask(enqueueTaskInput{
		Ctx: context.Background(), Actor: Actor{ID: "u1"}, OrderID: "order-create",
		Req:      generationsvc.CreateTaskRequest{Type: "canvas_image", Prompt: "hello", IdempotencyKey: "bill-op"},
		TaskType: "canvas_image", Mode: "image", ModelKey: "demo",
		Channel: channelsdto.ChannelRuntime{ID: "c1", Name: "系统渠道"},
		Row:     ChannelModel{ID: "row-1", ChannelID: "c1", ModelKey: "demo", Capability: "image", Protocol: "decl-image", Enabled: true},
		Input:   map[string]any{"mode": "image", "prompt": "hello"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(marked) != 1 || marked[0] != "order-create|" {
		t.Fatalf("MarkBillingRunning calls=%v task=%s", marked, task.ID)
	}
}

func TestConcurrentCreateAdmissionSerializesSameAccount(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var admitted atomic.Int32
	svc := New(store, Deps{
		Storage: StorageDeps{
			AdmitMediaTaskCreate: func(tx *gorm.DB, userID string, _ int64) error {
				if tx == nil {
					return errors.New("admission store is nil")
				}
				count, err := generationrepository.NewStore(tx).CountUserTasks(userID)
				if err != nil {
					return err
				}
				if count >= 1 {
					return errors.New("task count exceeded")
				}
				admitted.Add(1)
				return nil
			},
		},
	})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			errs[idx] = store.Transaction(func(tx *gorm.DB) error {
				if err := svc.admitMediaTaskCreateInTx(tx, "u1", generationsvc.CreateTaskRequest{Prompt: "p", Input: map[string]any{"prompt": "p"}}); err != nil {
					return err
				}
				return generationrepository.NewStore(tx).CreateTask(&generationdto.Task{
					ID: "task-admit-" + string(rune('a'+idx)), UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusQueued,
				})
			})
		}(i)
	}
	wg.Wait()
	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		}
	}
	count, err := generationrepository.NewStore(store).CountUserTasks("u1")
	if err != nil {
		t.Fatal(err)
	}
	if success != 1 || count != 1 {
		t.Fatalf("success=%d count=%d admitted=%d errs=%v", success, count, admitted.Load(), errs)
	}
}

func TestHiddenTaskStillCompletesInBackground(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "hide-complete", Capability: "image", BillingMode: billingdto.BillingModeFixedRequest,
		UnitPriceMicrocredits: 1000, ReservedAmountMicrocredits: 1000, RequestHash: "hide-complete",
	}, 1000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-hide-complete", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-hide",
	})
	if err := generationrepository.NewStore(store).HideTaskForUser("u1", task.ID); err != nil {
		t.Fatal(err)
	}
	svc := billingFinalizeService(store, func(deps *Deps) {
		deps.Storage.StoreGeneratedResource = func(context.Context, *gorm.DB, string, string, []byte, int, int, int64) (generationdto.StoredResource, error) {
			return generationdto.StoredResource{ID: "res-hide", URL: "https://cdn.example/hide.png", StorageKey: "resource:res-hide", Bytes: 3, MimeType: "image/png"}, nil
		}
	})
	result := map[string]any{"mode": "image", "media": []any{map[string]any{"mediaType": "image", "dataUrl": "data:image/png;base64,AQID"}}}
	if err := svc.succeedUnifiedTask(context.Background(), task, "worker-test", result, 100); err != nil {
		t.Fatal(err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusSucceeded || stored.UserHiddenAt == nil {
		t.Fatalf("hidden complete task=%+v", stored)
	}
	visible, err := generationrepository.NewStore(store).ListUserTasksFiltered("u1", nil, nil, nil, "", 0, 20)
	if err != nil || len(visible) != 0 {
		t.Fatalf("visible=%+v err=%v", visible, err)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusSettled {
		t.Fatalf("order=%+v", storedOrder)
	}
}

func TestRefundedRecoveryDoesNotAutoChargeUntilAdminRestore(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "refund-recover", Capability: "image", BillingMode: billingdto.BillingModeFixedRequest,
		UnitPriceMicrocredits: 1000, ReservedAmountMicrocredits: 1000, RequestHash: "refund-recover",
	}, 2000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-refund-recover", Type: "canvas_image", BillingOrderID: order.ID,
	})
	if err := billingsvc.UpdateBillingOrderTaskID(store, order.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	svc := billingFinalizeService(store, func(deps *Deps) {
		deps.Billing.GetBillingOrder = func(tx *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
			loaded, err := billingsvc.GetBillingOrder(tx, orderID)
			if err != nil || loaded == nil {
				return nil, err
			}
			return &generationdto.BillingOrderView{ID: loaded.ID, UserID: loaded.UserID, Status: loaded.Status}, nil
		}
		deps.Storage.StoreGeneratedResource = func(context.Context, *gorm.DB, string, string, []byte, int, int, int64) (generationdto.StoredResource, error) {
			return generationdto.StoredResource{ID: "res-recover", URL: "https://cdn.example/recover.png", StorageKey: "resource:res-recover", Bytes: 3, MimeType: "image/png"}, nil
		}
	})
	if err := svc.failUnifiedTask(context.Background(), task, "worker-test", kernel.BadRequest("提示词不能为空")); err == nil {
		t.Fatal("expected failure cause")
	}
	refunded, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if refunded.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("unsubmitted failure should refund: %+v", refunded)
	}
	failed, _ := generationrepository.NewStore(store).GetTask(task.ID)
	result := map[string]any{"mode": "image", "media": []any{map[string]any{"mediaType": "image", "dataUrl": "data:image/png;base64,AQID"}}}
	adminActor := Actor{ID: "admin-recover", Role: "admin"}
	if _, err := svc.completeRecoveredTask(context.Background(), adminActor, failed, result, false); err != nil {
		t.Fatal(err)
	}
	afterRecover, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if afterRecover.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("recover without charge mutated billing: %+v", afterRecover)
	}

	order2 := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "refund-charge", Capability: "image", BillingMode: billingdto.BillingModeFixedRequest,
		UnitPriceMicrocredits: 1000, ReservedAmountMicrocredits: 1000, RequestHash: "refund-charge",
	}, 1000)
	task2 := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-refund-charge", Type: "canvas_image", BillingOrderID: order2.ID,
	})
	if err := billingsvc.UpdateBillingOrderTaskID(store, order2.ID, task2.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.failUnifiedTask(context.Background(), task2, "worker-test", kernel.BadRequest("提示词不能为空")); err == nil {
		t.Fatal("expected failure cause")
	}
	failed2, _ := generationrepository.NewStore(store).GetTask(task2.ID)
	if _, err := svc.completeRecoveredTask(context.Background(), adminActor, failed2, result, true); err != nil {
		t.Fatal(err)
	}
	chargedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order2.ID)
	if chargedOrder.Status != billingdto.BillingStatusSettled || chargedOrder.ActualAmountMicrocredits != 1000 {
		t.Fatalf("charge=true must really settle via RestoreRefundedOrderChargeInTx: %+v", chargedOrder)
	}
	listed, err := billingsvc.ListAdminBillingOrders(store, generationsvc.FailedTaskIDs, testBillingTaskSnapshots(), "refunded", order.ID, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	reviewVersion := ""
	for _, item := range listed.Orders {
		if item.ID == order.ID {
			reviewVersion = item.ReviewVersion
		}
	}
	if reviewVersion == "" {
		t.Fatalf("missing review version: %+v", listed)
	}
	if _, err := billingsvc.RestoreRefundedBillingCharge(store, usersdto.Actor{ID: "admin-1", Role: "admin"}, order.ID, billingsvc.AdminSettlementEvidenceRequest{
		ReviewVersion: reviewVersion, AmountMicrocredits: 1000, Note: "管理员显式补扣",
	}, testBillingTaskSnapshots()); err != nil {
		t.Fatal(err)
	}
	charged, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if charged.Status != billingdto.BillingStatusSettled {
		t.Fatalf("manual charge=%+v", charged)
	}
}

func TestTaskContentCleanupStartupScanAndCancel(t *testing.T) {
	store := testdb.OpenTestDB(t)
	expired := time.Now().Add(-time.Minute)
	task := generationdto.Task{
		ID: "draft-expired", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded,
		ExecutionKind: generationdto.ExecutionKindAgentDraft, ContentExpiresAt: &expired, ResultJSON: `{"draft":{}}`, TextDraft: "secret",
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- svc.RunTaskContentCleanup(ctx) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := generationrepository.NewStore(store).GetTask(task.ID)
		if got != nil && got.ContentPurgedAt != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if got == nil || got.ContentPurgedAt == nil || got.TextDraft != "" {
		t.Fatalf("startup scan did not purge: %+v", got)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup worker did not exit after cancel")
	}
}

func TestClaimNextTaskDoesNotRequireProviderRequestID(t *testing.T) {
	store := testdb.OpenTestDB(t)
	task := generationdto.Task{ID: "claim-empty-provider", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusQueued, Provider: "declarative-image"}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	claimed, err := generationrepository.NewStore(store).ClaimNextTask("worker-claim", time.Minute)
	if err != nil || claimed == nil || claimed.ID != task.ID {
		t.Fatalf("claimed=%+v err=%v", claimed, err)
	}
}
