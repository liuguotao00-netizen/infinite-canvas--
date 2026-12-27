package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func idempotentWorkflowCreateService(t *testing.T, store *gorm.DB, submitCalls *int, reserved *int) Service {
	t.Helper()
	return New(store, Deps{
		Settings: SettingsDeps{
			FeatureEnabled: func(*gorm.DB, string) (bool, error) { return false, nil },
		},
		Billing: BillingDeps{
			ReserveBillingForModel: func(*gorm.DB, billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
				*reserved++
				return nil, errors.New("credits off should not reserve")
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
			PrepareWorkflow: func(tx *gorm.DB, _ context.Context, actor Actor, _ channelsdto.ChannelRuntime, _ ChannelModel, _ WorkflowEntry, input WorkflowRunInput, billingOrderID string, _ float64) (WorkflowPreparation, error) {
				taskID := "wf-image-" + input.IdempotencyKey
				if err := generationrepository.NewStore(tx).CreateTask(&generationdto.Task{
					ID: taskID, UserID: actor.ID, IdempotencyKey: input.IdempotencyKey, RequestHash: input.RequestHash,
					ClientTaskID: input.ClientTaskID, ExecutionKind: generationdto.ExecutionKindWorkflow,
					ProjectID: input.SourceID, Source: input.Source, Type: "canvas_image",
					Provider: taskstate.WorkflowProviderRunningHub, Model: "wf-model-1",
					Status: taskstate.TaskStatusQueued, BillingOrderID: billingOrderID, CreatedAt: time.Now(), UpdatedAt: time.Now(),
				}); err != nil {
					return WorkflowPreparation{}, err
				}
				return WorkflowPreparation{TaskID: taskID, Result: WorkflowTaskResult{ID: taskID, Status: "queued"}}, nil
			},
			SubmitWorkflow: func(*gorm.DB, context.Context, Actor, channelsdto.ChannelRuntime, ChannelModel, WorkflowEntry, WorkflowRunInput, string, string, float64) (WorkflowTaskResult, error) {
				*submitCalls++
				return WorkflowTaskResult{Status: "running"}, nil
			},
		},
	})
}

func TestCreateTaskIdempotentReplayAndConflictWithoutCredits(t *testing.T) {
	store := testdb.OpenTestDB(t)
	submitCalls, reserved := 0, 0
	svc := idempotentWorkflowCreateService(t, store, &submitCalls, &reserved)
	req := generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张图", Source: "canvas", ClientTaskID: "client-1", IdempotencyKey: "same-op",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1"}},
	}
	first, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req))
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	second, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if first.Task.ID == "" || first.Task.ID != second.Task.ID {
		t.Fatalf("replay id first=%s second=%s", first.Task.ID, second.Task.ID)
	}
	if submitCalls != 1 || reserved != 0 {
		t.Fatalf("submitCalls=%d reserved=%d", submitCalls, reserved)
	}
	req.Prompt = "另一张图"
	_, err = svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req))
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonIdempotencyKeyConflict {
		t.Fatalf("conflict err=%v", err)
	}
	if _, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张图", Source: "canvas",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1"}},
	}); err == nil {
		t.Fatal("expected missing idempotencyKey")
	}
}

func TestCreateTaskReplayAfterHideDoesNotCreateAgain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	submitCalls, reserved := 0, 0
	svc := idempotentWorkflowCreateService(t, store, &submitCalls, &reserved)
	req := generationsvc.CreateTaskRequest{
		Type: "canvas_image", Prompt: "生成一张图", Source: "canvas", ClientTaskID: "client-hide", IdempotencyKey: "hide-op",
		Input: map[string]any{"config": map[string]any{"channelId": "ch-1", "model": "wf-model-1"}},
	}
	first, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteTaskPublic("u1", first.Task.ID); err != nil {
		t.Fatal(err)
	}
	replay, err := svc.CreateTask(context.Background(), Actor{ID: "u1", Role: "user"}, cloneCreateTaskRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	if replay.Task.ID != first.Task.ID {
		t.Fatalf("hidden replay id=%s want %s", replay.Task.ID, first.Task.ID)
	}
	if submitCalls != 1 {
		t.Fatalf("hidden replay resubmitted: %d", submitCalls)
	}
	count, err := generationrepository.NewStore(store).CountUserTasks("u1")
	if err != nil || count != 0 {
		t.Fatalf("visible count=%d err=%v", count, err)
	}
}

func cloneCreateTaskRequest(req generationsvc.CreateTaskRequest) generationsvc.CreateTaskRequest {
	cloned := req
	if req.Input != nil {
		cloned.Input = map[string]any{}
		for key, value := range req.Input {
			cloned.Input[key] = value
		}
		if cfg, ok := req.Input["config"].(map[string]any); ok {
			copied := map[string]any{}
			for key, value := range cfg {
				copied[key] = value
			}
			cloned.Input["config"] = copied
		}
	}
	return cloned
}
