package application

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestPrepareWorkflowMarksBillingRunningWithoutTaskID(t *testing.T) {
	store := database.OpenTestDB(t)
	var marked string
	svc := New(store, Deps{
		MarkBillingRunning: func(_ *gorm.DB, orderID, providerRequestID string) error {
			marked = orderID + "|" + providerRequestID
			return nil
		},
		UpdateBillingOrderTaskID: func(*gorm.DB, string, string) error { return nil },
	})
	prepared, err := svc.PrepareChannelModelWorkflow(store, context.Background(), Actor{ID: "u1"}, channelsdto.ChannelRuntime{
		ID: "ch-1", Name: "RH", Enabled: true, APIFormat: "runninghub",
	}, ChannelModel{
		ModelKey: "wf-model-1", Protocol: "runninghub-workflow-image",
	}, WorkflowEntry{Provider: "runninghub", Kind: "workflow", WorkflowID: "wf-1", Title: "WF", Capability: "image", Enabled: true}, workflowssvc.WorkflowRunInput{
		ExpectedCapability: "image", Prompt: "cat", IdempotencyKey: "prep-bill", RequestHash: "hash-prep",
	}, "order-prep", 0)
	if err != nil {
		t.Fatal(err)
	}
	if marked != "order-prep|" {
		t.Fatalf("marked=%q task=%s", marked, prepared.TaskID)
	}
	record, err := generationsvc.GetWorkflowTaskRecordByID(store, prepared.TaskID)
	if err != nil || record == nil || record.ProviderRequestID != "" {
		t.Fatalf("record=%+v err=%v", record, err)
	}
}

func TestMarkRunningHubTaskBindsRealUpstreamID(t *testing.T) {
	store := database.OpenTestDB(t)
	task := generationdto.Task{
		ID: "wf-bind", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: taskstate.TaskStatusQueued, ExecutionKind: generationdto.ExecutionKindWorkflow,
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{})
	if err := svc.markRunningHubTask(store, "u1", task.ID, "rh-real-9"); err != nil {
		t.Fatal(err)
	}
	got, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if got.ProviderRequestID != "rh-real-9" || got.Status != taskstate.TaskStatusRunning {
		t.Fatalf("got=%+v", got)
	}
}

func TestDraftReplayProcessingExpiryAndNoDuplicateCreate(t *testing.T) {
	store := database.OpenTestDB(t)
	now := time.Now()
	processing := generationdto.Task{
		ID: "draft-processing", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindAgentDraft, IdempotencyKey: "draft-proc",
		RequestHash: generationsvc.DraftRequestHash("画一个流程", "", "", "", nil), Model: "m-text",
	}
	if err := generationrepository.NewStore(store).CreateTask(&processing); err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{
		UserFromContext: func(context.Context) (Actor, bool) { return Actor{ID: "u1"}, true },
	})
	resp, err := svc.DraftCreativeWorkflow(context.Background(), workflowssvc.WorkflowAgentDraftRequest{Prompt: "画一个流程", IdempotencyKey: "draft-proc"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "processing" || resp.DraftID != processing.ID || resp.Draft != nil {
		t.Fatalf("processing replay=%+v", resp)
	}

	validUntil := now.Add(time.Hour)
	ready := generationdto.Task{
		ID: "draft-ready", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded,
		ExecutionKind: generationdto.ExecutionKindAgentDraft, IdempotencyKey: "draft-ready",
		RequestHash: generationsvc.DraftRequestHash("已完成草稿", "", "", "", nil), Model: "m-text",
		ResultJSON: `{"draft":{"name":"ok"},"warnings":[],"model":"m-text"}`, ContentExpiresAt: &validUntil, CompletedAt: &now,
	}
	if err := generationrepository.NewStore(store).CreateTask(&ready); err != nil {
		t.Fatal(err)
	}
	okResp, err := svc.DraftCreativeWorkflow(context.Background(), workflowssvc.WorkflowAgentDraftRequest{Prompt: "已完成草稿", IdempotencyKey: "draft-ready"})
	if err != nil || okResp.Status != "succeeded" {
		t.Fatalf("valid draft=%+v err=%v", okResp, err)
	}
	boundary := time.Now()
	if err := generationrepository.NewStore(store).UpdateTaskFields(ready.ID, map[string]any{"content_expires_at": boundary}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DraftCreativeWorkflow(context.Background(), workflowssvc.WorkflowAgentDraftRequest{Prompt: "已完成草稿", IdempotencyKey: "draft-ready"}); err == nil {
		t.Fatal("expected 24h boundary expiry")
	}

	expiredAt := now.Add(-time.Second)
	expired := generationdto.Task{
		ID: "draft-expired-replay", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded,
		ExecutionKind: generationdto.ExecutionKindAgentDraft, IdempotencyKey: "draft-expired",
		RequestHash: generationsvc.DraftRequestHash("过期草稿", "", "", "", nil), Model: "m-text",
		ResultJSON: `{"draft":{"name":"old"}}`, ContentExpiresAt: &expiredAt,
	}
	if err := generationrepository.NewStore(store).CreateTask(&expired); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DraftCreativeWorkflow(context.Background(), workflowssvc.WorkflowAgentDraftRequest{Prompt: "过期草稿", IdempotencyKey: "draft-expired"}); err == nil {
		t.Fatal("expected expired replay error")
	}
	count := int64(0)
	if err := store.Model(&generationdto.Task{}).Where("user_id = ? AND idempotency_key = ?", "u1", "draft-expired").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expired replay created extra drafts: %d", count)
	}
}

func TestWorkflowResultConvergenceCancel(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := New(store, Deps{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- svc.RunWorkflowResultConvergence(ctx) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("convergence worker did not exit after cancel")
	}
}

func TestUpstreamRequestIDFromDraftResponse(t *testing.T) {
	if got := upstreamRequestIDFromDraftResponse([]byte(`{"id":"chatcmpl-1"}`)); got != "chatcmpl-1" {
		t.Fatalf("got=%q", got)
	}
	if got := upstreamRequestIDFromDraftResponse([]byte(`{"choices":[]}`)); got != "" {
		t.Fatalf("missing id forged: %q", got)
	}
}
