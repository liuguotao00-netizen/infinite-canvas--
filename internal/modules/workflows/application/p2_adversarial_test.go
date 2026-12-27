package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflows "mfncanvas/internal/modules/workflows"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	taskstate "mfncanvas/internal/shared/taskstate"
	"mfncanvas/internal/testutil/testdb"
)

// B-A2：RunningHub 轮询遇到 HTTP 429 限流必须走可重试轮询，绝不返回 ErrRunningHubTaskTerminal 导致静默全额退款。
func TestRunningHubPoll429DoesNotTerminateOrRefund(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":429,"msg":"rate limited"}`))
	}))
	defer server.Close()

	store := testdb.OpenTestDB(t)
	var finalized atomic.Int32
	channel := channelsdto.ChannelRuntime{
		ID: "ch-rh-429", Name: "RH", BaseURL: server.URL, APIKey: "rh-key", APIFormat: "runninghub", Enabled: true,
	}
	svc := New(store, Deps{
		SafeProxyHTTPClient: func() *http.Client { return server.Client() },
		LoadSystemChannels: func(*gorm.DB) ([]channelsdto.ChannelRuntime, error) {
			return []channelsdto.ChannelRuntime{channel}, nil
		},
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, _ WorkflowBillingOutcome) error {
			finalized.Add(1)
			return nil
		},
	})

	// 1. 直接轮询断言：绝不返回 ErrRunningHubTaskTerminal。
	urls, done, err := svc.PollRunningHubTask(context.Background(), channel, "rh-task-429", nil)
	if err == nil {
		t.Fatal("expected error on HTTP 429")
	}
	if errors.Is(err, workflowssvc.ErrRunningHubTaskTerminal) {
		t.Fatalf("HTTP 429 must never be treated as ErrRunningHubTaskTerminal: %v", err)
	}
	if done || len(urls) > 0 {
		t.Fatalf("unexpected done=%v urls=%v", done, urls)
	}

	// 2. 端到端 GetWorkflowTask 断言：任务保持 running，绝不触发退款/终态收敛。
	inputJSON, _ := json.Marshal(map[string]any{
		"workflow": true,
		"exec":     map[string]any{"channelId": channel.ID, "capability": "image"},
	})
	task := &generationdto.Task{
		ID: "wf-rh-poll-429", UserID: "u-rh-429", ExecutionKind: generationdto.ExecutionKindWorkflow,
		ProviderSubmitKey: "wf-rh-poll-429", ProviderDispatchState: generationdto.ProviderDispatchAccepted,
		ProviderRequestID: "rh-upstream-429", BillingOrderID: "bo-rh-429",
		Source: "canvas", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		Provider: "runninghub", Model: "rh-model", InputJSON: string(inputJSON),
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	res, err := svc.GetWorkflowTask(store, context.Background(), Actor{ID: "u-rh-429"}, task.ID)
	if err != nil {
		t.Fatalf("GetWorkflowTask: %v", err)
	}
	if res.Status != "running" {
		t.Fatalf("task status = %q, want running", res.Status)
	}
	if finalized.Load() != 0 {
		t.Fatalf("finalized = %d, want 0 (429 must never refund)", finalized.Load())
	}
}

// M-A3：已取得 upstreamID 的 RunningHub 运行中任务超过有界总超时后，必须收敛为 failed + unknown + uncertain。
func TestRunningHubRunningTaskBoundedMaxDurationConvergesUncertain(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":804,"msg":"RUNNING"}`))
	}))
	defer server.Close()

	store := testdb.OpenTestDB(t)
	channel := channelsdto.ChannelRuntime{
		ID: "ch-rh-timeout", Name: "RH", BaseURL: server.URL, APIKey: "rh-key", APIFormat: "runninghub", Enabled: true,
	}
	var outcomes []WorkflowBillingOutcome
	svc := New(store, Deps{
		SafeProxyHTTPClient: func() *http.Client { return server.Client() },
		LoadSystemChannels: func(*gorm.DB) ([]channelsdto.ChannelRuntime, error) {
			return []channelsdto.ChannelRuntime{channel}, nil
		},
		RunningHubTaskMaxDuration: time.Minute,
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
			outcomes = append(outcomes, outcome)
			return nil
		},
	})
	inputJSON, _ := json.Marshal(map[string]any{
		"workflow": true,
		"exec":     map[string]any{"channelId": channel.ID, "capability": "image"},
	})
	task := &generationdto.Task{
		ID: "wf-rh-maxdur", UserID: "u-rh-maxdur", ExecutionKind: generationdto.ExecutionKindWorkflow,
		ProviderSubmitKey: "wf-rh-maxdur", ProviderDispatchState: generationdto.ProviderDispatchAccepted,
		ProviderRequestID: "rh-upstream-maxdur", BillingOrderID: "bo-rh-maxdur",
		Source: "canvas", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		Provider: "runninghub", Model: "rh-model", InputJSON: string(inputJSON),
		CreatedAt: time.Now().Add(-2 * time.Minute),
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	res, err := svc.GetWorkflowTask(store, context.Background(), Actor{ID: "u-rh-maxdur"}, task.ID)
	if err != nil {
		t.Fatalf("GetWorkflowTask: %v", err)
	}
	if res.Status != "failed" {
		t.Fatalf("status = %q, want failed", res.Status)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored == nil || stored.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("stored = %+v, want dispatch=unknown", stored)
	}
	if len(outcomes) != 1 || !outcomes[0].Review || outcomes[0].Evidence.SubmissionOutcome != "unknown" {
		t.Fatalf("outcomes = %+v, want Review=true SubmissionOutcome=unknown", outcomes)
	}
}

// H-A4：任务已进入 sending 时，CompleteComfyBridge 收到 status=failed 且空 dispatchState 一律收敛为 unknown/uncertain，
// 且 QueryBillingTask 查单同样返回 unknown，彻底封堵静默退款逃逸。
func TestComfyBridgeSendingEmptyDispatchStateConvergesUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now()
	bridge := workflowsmodel.ComfyBridge{
		ID: "bridge-ha4-1", OwnerScope: "system", OwnerID: "system", Name: "b1",
		TokenHash: "h1", Enabled: true, LastSeenAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&bridge).Error; err != nil {
		t.Fatal(err)
	}
	task := &generationdto.Task{
		ID: "wf-comfy-ha4-1", UserID: "u-ha4", ExecutionKind: generationdto.ExecutionKindWorkflow,
		ProviderSubmitKey: "wf-comfy-ha4-1", ProviderDispatchState: taskstate.DispatchPending,
		BillingOrderID: "bo-comfy-ha4-1", Source: "canvas", Type: "canvas_image",
		Status: taskstate.TaskStatusQueued, Provider: "comfyui", Model: "comfy-m",
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	var outcomes []WorkflowBillingOutcome
	svc := New(store, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
			outcomes = append(outcomes, outcome)
			return nil
		},
	})
	req, err := svc.QueueComfyBridge(store, "system", "system", bridge.ID, task.ID, "execute_workflow", map[string]any{"workflowId": "w1"})
	if err != nil {
		t.Fatalf("QueueComfyBridge: %v", err)
	}
	ref := ComfyBridgeRef{ID: bridge.ID, OwnerScope: "system", OwnerID: "system"}
	job, err := svc.PollComfyBridge(context.Background(), ref, "execute")
	if err != nil || job == nil || job.ID != req.ID {
		t.Fatalf("PollComfyBridge: job=%+v err=%v", job, err)
	}
	// 认领后任务已进入 sending，模拟旧 Bridge 客户端不带 dispatchState 回传 failed。
	accepted, err := svc.CompleteComfyBridge(context.Background(), ref, job.ID, job.LeaseToken, "failed", map[string]any{}, "bridge crashed")
	if err != nil || !accepted {
		t.Fatalf("CompleteComfyBridge: accepted=%v err=%v", accepted, err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("stored task = %+v, want failed + unknown", stored)
	}
	if len(outcomes) != 1 || !outcomes[0].Review || outcomes[0].Evidence.SubmissionOutcome != "unknown" || outcomes[0].Evidence.UpstreamFailed {
		t.Fatalf("outcomes = %+v, want Review=true unknown", outcomes)
	}
	updatedReq, err := workflowsrepository.NewStore(store).GetComfyBridgeRequest(req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(updatedReq.CheckpointJSON) {
		t.Fatalf("checkpoint = %q, want dispatch=unknown", updatedReq.CheckpointJSON)
	}
	// 清空 settlement_evidence_json 验证 QueryBillingTask 从 bridge 行推导同样不退化为 UpstreamFailed=true。
	if err := store.Exec("UPDATE tasks SET status = 'running', settlement_evidence_json = '' WHERE id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	qRes, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{TaskID: task.ID, UserID: "u-ha4"})
	if err != nil {
		t.Fatalf("QueryBillingTask: %v", err)
	}
	if qRes.Evidence.SubmissionOutcome != "unknown" || qRes.Evidence.UpstreamFailed {
		t.Fatalf("query evidence = %+v, want unknown & UpstreamFailed=false", qRes.Evidence)
	}
}

// H-A4：无 checkpoint 的 claimed 请求超时，ExpireComfyBridgeRequests 必须显式落 dispatch=unknown 并收敛 uncertain。
func TestComfyBridgeClaimedTimeoutWithoutCheckpointMarksUnknown(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now()
	bridge := workflowsmodel.ComfyBridge{
		ID: "bridge-ha4-2", OwnerScope: "system", OwnerID: "system", Name: "b2",
		TokenHash: "h2", Enabled: true, LastSeenAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&bridge).Error; err != nil {
		t.Fatal(err)
	}
	task := &generationdto.Task{
		ID: "wf-comfy-ha4-2", UserID: "u-ha4", ExecutionKind: generationdto.ExecutionKindWorkflow,
		ProviderSubmitKey: "wf-comfy-ha4-2", ProviderDispatchState: taskstate.DispatchPending,
		BillingOrderID: "bo-comfy-ha4-2", Source: "canvas", Type: "canvas_image",
		Status: taskstate.TaskStatusQueued, Provider: "comfyui", Model: "comfy-m",
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	var outcomes []WorkflowBillingOutcome
	svc := New(store, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
			outcomes = append(outcomes, outcome)
			return nil
		},
	})
	req, err := svc.QueueComfyBridge(store, "system", "system", bridge.ID, task.ID, "execute_workflow", map[string]any{"workflowId": "w2"})
	if err != nil {
		t.Fatalf("QueueComfyBridge: %v", err)
	}
	ref := ComfyBridgeRef{ID: bridge.ID, OwnerScope: "system", OwnerID: "system"}
	job, err := svc.PollComfyBridge(context.Background(), ref, "execute")
	if err != nil || job == nil {
		t.Fatalf("PollComfyBridge: job=%+v err=%v", job, err)
	}
	// 无任何 checkpoint，直接模拟请求过期。
	if err := store.Model(&workflowsmodel.ComfyBridgeRequest{}).Where("id = ?", req.ID).Update("expires_at", now.Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExpireComfyBridgeRequests(context.Background(), store, bridge.ID); err != nil {
		t.Fatalf("ExpireComfyBridgeRequests: %v", err)
	}
	expiredReq, err := workflowsrepository.NewStore(store).GetComfyBridgeRequest(req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if expiredReq.Status != "failed" || !workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(expiredReq.CheckpointJSON) {
		t.Fatalf("expiredReq = %+v, want failed with checkpoint dispatch=unknown", expiredReq)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchUnknown {
		t.Fatalf("stored task = %+v, want failed + unknown", stored)
	}
	if len(outcomes) != 1 || !outcomes[0].Review || outcomes[0].Evidence.SubmissionOutcome != "unknown" {
		t.Fatalf("outcomes = %+v, want Review=true unknown", outcomes)
	}
}
