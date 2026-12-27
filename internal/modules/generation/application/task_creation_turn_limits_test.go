package application

import (
	"context"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func turnLimitVideoService(t *testing.T, store *gorm.DB, taskType string) Service {
	t.Helper()
	capability := "video"
	if taskType == "canvas_image" {
		capability = "image"
	}
	protocol := taskstate.WorkflowProviderRunningHub + "-workflow-" + capability
	return New(store, Deps{
		Settings: SettingsDeps{FeatureEnabled: func(*gorm.DB, string) (bool, error) { return false, nil }},
		Billing: BillingDeps{ReserveBillingForModel: func(*gorm.DB, billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
			return nil, errors.New("credits off should not reserve")
		}},
		Channels: ChannelDeps{
			ResolveSystemChannelModelSelection: func(_ *gorm.DB, _ func(string) (bool, error), _ Actor, input map[string]any, _ string, _ string) (map[string]any, error) {
				return input, nil
			},
			ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
			GetModelChannel: func(*gorm.DB, string) (channelsdto.ChannelRuntime, bool, error) {
				return channelsdto.ChannelRuntime{ID: "ch-1", Name: "系统渠道", Enabled: true}, true, nil
			},
			GetChannelModel: func(*gorm.DB, string, string) (ChannelModel, bool, error) {
				return ChannelModel{ID: "cm-1", ChannelID: "ch-1", ModelKey: "wf-model-1", Capability: capability, Protocol: protocol, Enabled: true}, true, nil
			},
			AttachChannelModelPriceTiers: func(*gorm.DB, *ChannelModel) error { return nil },
			ResolveStoredChannelModelCapability: func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{Workflow: &channelsvc.WorkflowCapabilityConfig{Kind: "workflow"}}, nil
			},
		},
		Workflows: WorkflowDeps{
			PrepareWorkflow: func(tx *gorm.DB, _ context.Context, actor Actor, _ channelsdto.ChannelRuntime, _ ChannelModel, _ WorkflowEntry, input WorkflowRunInput, billingOrderID string, _ float64) (WorkflowPreparation, error) {
				taskID := "wf-" + input.IdempotencyKey
				if err := generationrepository.NewStore(tx).CreateTask(&generationdto.Task{
					ID: taskID, UserID: actor.ID, IdempotencyKey: input.IdempotencyKey, RequestHash: input.RequestHash,
					ClientTaskID: input.ClientTaskID, ExecutionKind: generationdto.ExecutionKindWorkflow,
					Type: taskType, Provider: taskstate.WorkflowProviderRunningHub, Status: taskstate.TaskStatusQueued,
					BillingOrderID: billingOrderID,
				}); err != nil {
					return WorkflowPreparation{}, err
				}
				return WorkflowPreparation{TaskID: taskID, Result: WorkflowTaskResult{ID: taskID, Status: "queued"}}, nil
			},
			SubmitWorkflow: func(*gorm.DB, context.Context, Actor, channelsdto.ChannelRuntime, ChannelModel, WorkflowEntry, WorkflowRunInput, string, string, float64) (WorkflowTaskResult, error) {
				return WorkflowTaskResult{Status: "running"}, nil
			},
		},
	})
}

func turnLimitRequest(key string, seconds any, trusted *generationsvc.TrustedTaskContext) generationsvc.CreateTaskRequest {
	config := map[string]any{"channelId": "ch-1", "model": "wf-model-1"}
	if seconds != nil {
		config["videoSeconds"] = seconds
	}
	return generationsvc.CreateTaskRequest{
		Type: "canvas_video", Prompt: "镜头", Source: "agent", SourceID: "p1", NodeID: "n1",
		IdempotencyKey: key, Input: map[string]any{"mode": "video", "config": config}, Trusted: trusted,
	}
}

func TestCreateTaskEnforcesTurnMediaTaskAndVideoSecondLimits(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := turnLimitVideoService(t, store, "canvas_video")
	actor := Actor{ID: "u1", Role: "user"}
	trusted := &generationsvc.TrustedTaskContext{
		Agent: true, AgentTurnID: "turn-video-limit", MaxCredits: 0,
		MaxGenerationTasks: 2, MaxVideoSeconds: 10, MediaGeneration: true,
	}
	ctx := context.Background()

	first, err := svc.CreateTask(ctx, actor, turnLimitRequest("k1", "6", trusted))
	if err != nil {
		t.Fatalf("first video task: %v", err)
	}
	var stored generationmodel.Task
	if err := store.First(&stored, "id = ?", first.Task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.AgentTurnID != "turn-video-limit" || stored.VideoSeconds != 6 {
		t.Fatalf("首次任务未记录轮次或规范视频秒数: %+v", stored)
	}
	replay, err := svc.CreateTask(ctx, actor, turnLimitRequest("k1", "6", trusted))
	if err != nil || replay.Task.ID != first.Task.ID {
		t.Fatalf("幂等重放不应重复累计: %+v err=%v", replay, err)
	}
	tasks, usedSeconds, err := generationsvc.TurnMediaUsage(store, "u1", "turn-video-limit")
	if err != nil || tasks != 1 || usedSeconds != 6 {
		t.Fatalf("重放后用量 tasks=%d seconds=%d err=%v", tasks, usedSeconds, err)
	}

	_, err = svc.CreateTask(ctx, actor, turnLimitRequest("k2", "5", trusted))
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("超出视频秒数上限必须拒绝: %v", err)
	}
	if _, err := svc.CreateTask(ctx, actor, turnLimitRequest("k3", "4", trusted)); err != nil {
		t.Fatalf("第二笔合法视频任务失败: %v", err)
	}
	_, err = svc.CreateTask(ctx, actor, turnLimitRequest("k4", "1", trusted))
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("超出任务数上限必须拒绝: %v", err)
	}
	tasks, usedSeconds, err = generationsvc.TurnMediaUsage(store, "u1", "turn-video-limit")
	if err != nil || tasks != 2 || usedSeconds != 10 {
		t.Fatalf("最终累计用量 tasks=%d seconds=%d err=%v", tasks, usedSeconds, err)
	}
}

func TestCreateTaskRejectsInvalidTrustedCreditsAndIgnoresPublicAgentTurn(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := turnLimitVideoService(t, store, "canvas_video")
	actor := Actor{ID: "u1", Role: "user"}
	ctx := context.Background()
	for index, credits := range []float64{-1, 1.2345678, 1_000_001} {
		_, err := svc.CreateTask(ctx, actor, turnLimitRequest(fmt.Sprintf("bad-%d", index), "3", &generationsvc.TrustedTaskContext{
			Agent: true, AgentTurnID: "turn-bad", MaxCredits: credits, MediaGeneration: true,
		}))
		if err == nil {
			t.Fatalf("非法 maxCredits=%v 应被拒绝", credits)
		}
	}
	// 公开请求携带 input.agentTurn 不能授予轮次预算或影响任务归属。
	publicReq := turnLimitRequest("public-agent-turn", "3", nil)
	publicReq.Source = "agent"
	publicReq.Input["agentTurn"] = map[string]any{"turnId": "forged-turn", "maxCredits": 999}
	created, err := svc.CreateTask(ctx, actor, publicReq)
	if err != nil {
		t.Fatalf("public task create: %v", err)
	}
	var stored generationmodel.Task
	if err := store.First(&stored, "id = ?", created.Task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.AgentTurnID != "" || stored.VideoSeconds != 3 {
		t.Fatalf("公开请求不得写入客户端轮次: %+v", stored)
	}
}
