package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// TestWorkflowCreatePreparesTaskInsideTxAndSubmitsAfterCommit 验证工作流创建不再在数据库事务内做上游提交：
// PrepareWorkflow 在事务内落任务记录，SubmitWorkflow 在事务提交后执行并能看到已提交的子任务记录。
func TestWorkflowCreatePreparesTaskInsideTxAndSubmitsAfterCommit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	prepareInTx := false
	submitSawCommitted := false
	submitCalls := 0
	svc := New(store, Deps{
		Settings: SettingsDeps{
			FeatureEnabled: func(*gorm.DB, string) (bool, error) { return false, nil },
		},
		Channels: ChannelDeps{
			ResolveSystemChannelModelSelection: func(_ *gorm.DB, _ func(string) (bool, error), _ Actor, input map[string]any, _ string, _ string) (map[string]any, error) {
				return input, nil
			},
			ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
			GetModelChannel: func(*gorm.DB, string) (channelsdto.ChannelRuntime, bool, error) {
				return channelsdto.ChannelRuntime{ID: "ch-1", Name: "系统渠道", Enabled: true}, true, nil
			},
			GetChannelModel: func(*gorm.DB, string, string) (ChannelModel, bool, error) {
				return ChannelModel{
					ID: "cm-1", ChannelID: "ch-1", ModelKey: "wf-model-1", Capability: "image",
					Protocol: taskstate.WorkflowProviderRunningHub + "-workflow-image", Enabled: true,
				}, true, nil
			},
			AttachChannelModelPriceTiers: func(*gorm.DB, *ChannelModel) error { return nil },
			ResolveStoredChannelModelCapability: func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{Workflow: &channelsvc.WorkflowCapabilityConfig{Kind: "workflow"}}, nil
			},
		},
		Workflows: WorkflowDeps{
			PrepareWorkflow: func(tx *gorm.DB, _ context.Context, actor Actor, _ channelsdto.ChannelRuntime, _ ChannelModel, _ WorkflowEntry, _ WorkflowRunInput, billingOrderID string, _ float64) (WorkflowPreparation, error) {
				prepareInTx = tx != store && tx != nil
				if err := generationrepository.NewStore(tx).CreateTask(&generationdto.Task{
					ID: "wf-image-prepared", UserID: actor.ID, Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
					Status: taskstate.TaskStatusQueued, BillingOrderID: billingOrderID, CreatedAt: time.Now(), UpdatedAt: time.Now(),
				}); err != nil {
					return WorkflowPreparation{}, err
				}
				return WorkflowPreparation{TaskID: "wf-image-prepared", Result: WorkflowTaskResult{ID: "wf-image-prepared", Status: "queued"}}, nil
			},
			SubmitWorkflow: func(base *gorm.DB, _ context.Context, _ Actor, _ channelsdto.ChannelRuntime, _ ChannelModel, _ WorkflowEntry, _ WorkflowRunInput, taskID, _ string, _ float64) (WorkflowTaskResult, error) {
				submitCalls++
				task, err := generationrepository.NewStore(base).GetTask(taskID)
				if err == nil && task != nil {
					submitSawCommitted = true
				}
				return WorkflowTaskResult{ID: taskID, Status: "running"}, nil
			},
		},
	})
	result, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张图", Source: "canvas", ClientTaskID: "client-1", IdempotencyKey: "wf-create-1",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1"}},
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if !prepareInTx || !submitSawCommitted || submitCalls != 1 {
		t.Fatalf("prepareInTx=%v submitSawCommitted=%v submitCalls=%d", prepareInTx, submitSawCommitted, submitCalls)
	}
	if result.Task.ID != "wf-image-prepared" || result.Task.Status != taskstate.TaskStatusQueued {
		t.Fatalf("result task = %+v", result.Task)
	}
}

// TestWorkflowPrepareFailureRollsBackBillingAndTask 验证预建阶段失败时事务整体回滚，不留下任务记录。
func TestWorkflowPrepareFailureRollsBackBillingAndTask(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{
		Settings: SettingsDeps{
			FeatureEnabled: func(*gorm.DB, string) (bool, error) { return true, nil },
		},
		Billing: BillingDeps{
			QuoteModelPrice: func(*gorm.DB, billingsvc.QuoteRequest) error {
				return nil
			},
			ReserveBillingForModel: func(tx *gorm.DB, req billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
				if err := tx.Table("billing_orders").Create(map[string]any{
					"id": "order-rollback", "user_id": req.UserID, "idempotency_key": "rollback-key", "request_hash": "rollback-hash",
					"model_key": req.ModelKey, "capability": req.Capability, "status": billingdto.BillingStatusReserved,
					"reserved_amount_microcredits": 100, "billing_account_id": billingdto.PersonalAccountID(req.UserID),
				}).Error; err != nil {
					return nil, err
				}
				return &generationdto.BillingOrderView{ID: "order-rollback", UserID: req.UserID, Capability: req.Capability, Status: billingdto.BillingStatusReserved, ReservedAmountMicrocredits: 100}, nil
			},
		},
		Channels: ChannelDeps{
			ResolveSystemChannelModelSelection: func(_ *gorm.DB, _ func(string) (bool, error), _ Actor, input map[string]any, _ string, _ string) (map[string]any, error) {
				return input, nil
			},
			ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
			GetModelChannel: func(*gorm.DB, string) (channelsdto.ChannelRuntime, bool, error) {
				return channelsdto.ChannelRuntime{ID: "ch-1", Name: "系统渠道", Enabled: true}, true, nil
			},
			GetChannelModel: func(*gorm.DB, string, string) (ChannelModel, bool, error) {
				return ChannelModel{
					ID: "cm-1", ChannelID: "ch-1", ModelKey: "wf-model-1", Capability: "image",
					Protocol: taskstate.WorkflowProviderRunningHub + "-workflow-image", Enabled: true,
				}, true, nil
			},
			AttachChannelModelPriceTiers: func(*gorm.DB, *ChannelModel) error { return nil },
			ResolveStoredChannelModelCapability: func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{Workflow: &channelsvc.WorkflowCapabilityConfig{Kind: "workflow"}}, nil
			},
		},
		Workflows: WorkflowDeps{
			PrepareWorkflow: func(tx *gorm.DB, _ context.Context, actor Actor, _ channelsdto.ChannelRuntime, _ ChannelModel, _ WorkflowEntry, _ WorkflowRunInput, _ string, _ float64) (WorkflowPreparation, error) {
				_ = generationrepository.NewStore(tx).CreateTask(&generationdto.Task{
					ID: "wf-image-rollback", UserID: actor.ID, Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
					Status: taskstate.TaskStatusQueued, CreatedAt: time.Now(), UpdatedAt: time.Now(),
				})
				return WorkflowPreparation{}, kernel.BadRequest("预建失败")
			},
			SubmitWorkflow: func(*gorm.DB, context.Context, Actor, channelsdto.ChannelRuntime, ChannelModel, WorkflowEntry, WorkflowRunInput, string, string, float64) (WorkflowTaskResult, error) {
				t.Fatal("submit must not run when prepare fails")
				return WorkflowTaskResult{}, nil
			},
		},
	})
	if _, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张图", Source: "canvas", ClientTaskID: "client-1", IdempotencyKey: "rollback-key",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1", "priceTierId": "tier-1"}},
	}); err == nil {
		t.Fatal("expected prepare failure")
	}
	if task, err := generationrepository.NewStore(store).GetTask("wf-image-rollback"); err != nil || task != nil {
		t.Fatalf("rolled back task = %+v err=%v", task, err)
	}
	// 开启 FeatureCredits 后预授权订单与任务必须同事务回滚，不能留下孤儿账单。
	var orderCount int64
	if err := store.Table("billing_orders").Where("id = ?", "order-rollback").Count(&orderCount).Error; err != nil || orderCount != 0 {
		t.Fatalf("billing order not rolled back: count=%d err=%v", orderCount, err)
	}
}
