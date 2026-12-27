package bootstrap

import (
	"context"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// P0-6 缺口真实计费验收：Comfy Bridge 提交中断回传 failed + dispatch=unknown 时，
// 真实 FinalizeTaskOutcomeInTx 必须把账单置为 uncertain（不自动退款）。
func TestComfyBridgeUnknownSubmissionMarksBillingUncertain(t *testing.T) {
	env := newBootstrapTestEnv(t, nil)
	store := env.store
	now := time.Now()
	order := billingmodel.BillingOrder{
		ID: "order-comfy-unknown-real", UserID: "u-comfy-unknown", IdempotencyKey: "comfy-unknown-real",
		RequestHash: "hash-comfy-unknown-real", BillingAccountID: billingdto.PersonalAccountID("u-comfy-unknown"),
		ModelKey: "wf-model", BillingMode: billingdto.BillingModeFixedRequest, Status: billingdto.BillingStatusRunning,
		Quantity: 1, ReservedAmountMicrocredits: 1000, MultiplierBasisPoints: 10000,
		CreatedAt: now.UTC().Format(time.RFC3339), UpdatedAt: now.UTC().Format(time.RFC3339),
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	task := generationdto.Task{
		ID: "wf-comfy-unknown-real", UserID: order.UserID, Type: "canvas_image", Provider: taskstate.WorkflowProviderComfyUI,
		ExecutionKind: generationdto.ExecutionKindWorkflow, Status: taskstate.TaskStatusQueued,
		ProviderSubmitKey: "wf-comfy-unknown-real", ProviderDispatchState: taskstate.DispatchSending,
		BillingOrderID: order.ID, Model: "wf-model", RouteRun: 1,
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	leaseExpires := now.Add(time.Minute)
	request := workflowsmodel.ComfyBridgeRequest{
		ID: "req-comfy-unknown-real", BridgeID: "bridge-real", OwnerScope: "personal", OwnerID: order.UserID,
		TaskID: task.ID, Kind: "image", Status: "claimed", LeaseToken: "lease-real", LeaseExpiresAt: &leaseExpires,
		CheckpointJSON: `{"state":"submitting"}`, PayloadJSON: `{}`,
		ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&request).Error; err != nil {
		t.Fatal(err)
	}
	failure := "Bridge 在提交 ComfyUI 任务期间中断，无法确认 ComfyUI 是否已受理；未自动重发，费用待核对"
	ok, err := env.workflows.CompleteComfyBridge(context.Background(),
		workflowsapp.ComfyBridgeRef{ID: request.BridgeID, OwnerScope: request.OwnerScope, OwnerID: request.OwnerID},
		request.ID, request.LeaseToken, "failed", nil, failure, taskstate.DispatchUnknown)
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	storedOrder, err := billingsvc.GetBillingOrder(store, order.ID)
	if err != nil || storedOrder == nil {
		t.Fatalf("order=%+v err=%v", storedOrder, err)
	}
	if storedOrder.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("billing order status=%q, want uncertain (never refunded)", storedOrder.Status)
	}
	storedTask, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil || storedTask == nil {
		t.Fatalf("task=%+v err=%v", storedTask, err)
	}
	if storedTask.Status != taskstate.TaskStatusFailed || storedTask.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("task status=%q dispatch=%q, want failed + unknown", storedTask.Status, storedTask.ProviderDispatchState)
	}
	storedRequest, err := workflowsrepository.NewStore(store).GetComfyBridgeRequest(request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(storedRequest.CheckpointJSON) {
		t.Fatalf("request checkpoint=%s, want dispatch unknown", storedRequest.CheckpointJSON)
	}
}

// W0.5-02 回归：Comfy Bridge 已提交（checkpoint=submitted+promptId）回传无 dispatch 失败，
// 或回传 succeeded 但产物无法解析（含后续查单重入），账单必须始终为 uncertain 绝不静默退款。
func TestComfyBridgeSubmittedFailureAndResultParseFailureNeverAutoRefund(t *testing.T) {
	t.Run("submitted-failed-without-dispatch-stays-uncertain", func(t *testing.T) {
		env := newBootstrapTestEnv(t, nil)
		store := env.store
		now := time.Now()
		order := billingmodel.BillingOrder{
			ID: "order-comfy-sub-fail", UserID: "u-comfy-sub-fail", IdempotencyKey: "comfy-sub-fail",
			RequestHash: "hash-comfy-sub-fail", BillingAccountID: billingdto.PersonalAccountID("u-comfy-sub-fail"),
			ModelKey: "wf-model", BillingMode: billingdto.BillingModeFixedRequest, Status: billingdto.BillingStatusRunning,
			Quantity: 1, ReservedAmountMicrocredits: 1000, MultiplierBasisPoints: 10000,
			CreatedAt: now.UTC().Format(time.RFC3339), UpdatedAt: now.UTC().Format(time.RFC3339),
		}
		if err := store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		task := generationdto.Task{
			ID: "wf-comfy-sub-fail", UserID: order.UserID, Type: "canvas_image", Provider: taskstate.WorkflowProviderComfyUI,
			ExecutionKind: generationdto.ExecutionKindWorkflow, Status: taskstate.TaskStatusQueued,
			ProviderSubmitKey: "wf-comfy-sub-fail", ProviderDispatchState: taskstate.DispatchAccepted,
			BillingOrderID: order.ID, Model: "wf-model", RouteRun: 1,
		}
		if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
			t.Fatal(err)
		}
		leaseExpires := now.Add(time.Minute)
		request := workflowsmodel.ComfyBridgeRequest{
			ID: "req-comfy-sub-fail", BridgeID: "bridge-sub", OwnerScope: "personal", OwnerID: order.UserID,
			TaskID: task.ID, Kind: "image", Status: "claimed", LeaseToken: "lease-sub", LeaseExpiresAt: &leaseExpires,
			CheckpointJSON: `{"state":"submitted","promptId":"prompt-123"}`, PayloadJSON: `{}`,
			ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		}
		if err := store.Create(&request).Error; err != nil {
			t.Fatal(err)
		}
		ok, err := env.workflows.CompleteComfyBridge(context.Background(),
			workflowsapp.ComfyBridgeRef{ID: request.BridgeID, OwnerScope: request.OwnerScope, OwnerID: request.OwnerID},
			request.ID, request.LeaseToken, "failed", nil, "ComfyUI 任务超时", "")
		if err != nil || !ok {
			t.Fatalf("complete ok=%v err=%v", ok, err)
		}
		storedOrder, err := billingsvc.GetBillingOrder(store, order.ID)
		if err != nil || storedOrder == nil {
			t.Fatalf("order=%+v err=%v", storedOrder, err)
		}
		if storedOrder.Status != billingdto.BillingStatusUncertain {
			t.Fatalf("billing order status=%q, want uncertain (never refunded)", storedOrder.Status)
		}
	})

	t.Run("succeeded-unparsable-result-persists-review-marker-and-stays-uncertain", func(t *testing.T) {
		env := newBootstrapTestEnv(t, nil)
		store := env.store
		now := time.Now()
		order := billingmodel.BillingOrder{
			ID: "order-comfy-parse-fail", UserID: "u-comfy-parse-fail", IdempotencyKey: "comfy-parse-fail",
			RequestHash: "hash-comfy-parse-fail", BillingAccountID: billingdto.PersonalAccountID("u-comfy-parse-fail"),
			ModelKey: "wf-model", BillingMode: billingdto.BillingModeFixedRequest, Status: billingdto.BillingStatusRunning,
			Quantity: 1, ReservedAmountMicrocredits: 1000, MultiplierBasisPoints: 10000,
			CreatedAt: now.UTC().Format(time.RFC3339), UpdatedAt: now.UTC().Format(time.RFC3339),
		}
		if err := store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		task := generationdto.Task{
			ID: "wf-comfy-parse-fail", UserID: order.UserID, Type: "canvas_image", Provider: taskstate.WorkflowProviderComfyUI,
			ExecutionKind: generationdto.ExecutionKindWorkflow, Status: taskstate.TaskStatusQueued,
			ProviderSubmitKey: "wf-comfy-parse-fail", ProviderDispatchState: taskstate.DispatchAccepted,
			BillingOrderID: order.ID, Model: "wf-model", RouteRun: 1,
		}
		if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
			t.Fatal(err)
		}
		leaseExpires := now.Add(time.Minute)
		request := workflowsmodel.ComfyBridgeRequest{
			ID: "req-comfy-parse-fail", BridgeID: "bridge-parse", OwnerScope: "personal", OwnerID: order.UserID,
			TaskID: task.ID, Kind: "image", Status: "claimed", LeaseToken: "lease-parse", LeaseExpiresAt: &leaseExpires,
			CheckpointJSON: `{"state":"submitted","promptId":"prompt-456"}`, PayloadJSON: `{}`,
			ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		}
		if err := store.Create(&request).Error; err != nil {
			t.Fatal(err)
		}
		ok, err := env.workflows.CompleteComfyBridge(context.Background(),
			workflowsapp.ComfyBridgeRef{ID: request.BridgeID, OwnerScope: request.OwnerScope, OwnerID: request.OwnerID},
			request.ID, request.LeaseToken, "succeeded", map[string]any{"urls": []string{}}, "", "")
		if err != nil || !ok {
			t.Fatalf("complete ok=%v err=%v", ok, err)
		}
		storedOrder, err := billingsvc.GetBillingOrder(store, order.ID)
		if err != nil || storedOrder == nil {
			t.Fatalf("order=%+v err=%v", storedOrder, err)
		}
		if storedOrder.Status != billingdto.BillingStatusUncertain {
			t.Fatalf("billing order status=%q, want uncertain", storedOrder.Status)
		}
		storedRequest, err := workflowsrepository.NewStore(store).GetComfyBridgeRequest(request.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !workflowsrepository.ComfyBridgeCheckpointResultPersistenceFailed(storedRequest.CheckpointJSON) {
			t.Fatalf("checkpoint=%s, want result_persistence_failed marker preserved for subsequent polling/query", storedRequest.CheckpointJSON)
		}
	})
}
