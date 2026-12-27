package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// P0-6 / L-A1：RunningHub 提交 408/409/425/500 均须按结果未知收敛
// （任务 failed + dispatch=unknown、账单待核对且不重复提交）；明确业务拒绝 4xx（含 429 限流）允许按失败退款。
func TestRunningHubSubmitStatusClassification(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		wantReview bool
		wantState  string
	}{
		{"408 请求超时", http.StatusRequestTimeout, true, taskstate.DispatchUnknown},
		{"409 冲突", http.StatusConflict, true, taskstate.DispatchUnknown},
		{"425 过早", http.StatusTooEarly, true, taskstate.DispatchUnknown},
		{"429 限流", http.StatusTooManyRequests, false, taskstate.DispatchPending},
		{"500 服务端错误", http.StatusInternalServerError, true, taskstate.DispatchUnknown},
		{"400 明确业务拒绝", http.StatusBadRequest, false, taskstate.DispatchPending},
		{"401 认证拒绝", http.StatusUnauthorized, false, taskstate.DispatchPending},
		{"403 权限拒绝", http.StatusForbidden, false, taskstate.DispatchPending},
		{"404 不存在", http.StatusNotFound, false, taskstate.DispatchPending},
	}
	for index, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":"upstream rejected"}`))
			}))
			defer server.Close()

			store := testdb.OpenTestDB(t)
			outcomes := []WorkflowBillingOutcome{}
			svc := New(store, Deps{
				SafeProxyHTTPClient: func() *http.Client { return server.Client() },
				FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
					outcomes = append(outcomes, outcome)
					return nil
				},
			})
			channel := channelsdto.ChannelRuntime{ID: "ch-rh", Name: "RH", BaseURL: server.URL, APIKey: "k", APIFormat: "runninghub", Enabled: true}
			row := ChannelModel{ModelKey: "wf-model", Protocol: "runninghub-workflow-image", ProtocolRelease: "1"}
			entry := WorkflowEntry{Provider: "runninghub", Kind: "workflow", WorkflowID: "wf-1", Title: "WF", Capability: "image", Enabled: true, WorkflowJSON: map[string]any{"1": map[string]any{"class_type": "Test", "inputs": map[string]any{}}}}
			input := workflowssvc.WorkflowRunInput{
				ExpectedCapability: "image", Prompt: "cat",
				IdempotencyKey: "rh-status-" + string(rune('a'+index)), RequestHash: "hash-rh-status-" + string(rune('a'+index)),
			}
			actor := Actor{ID: "u1", Username: "user1"}
			billingOrderID := "order-rh-" + string(rune('a'+index))
			prepared, err := svc.PrepareChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, billingOrderID, 0)
			if err != nil {
				t.Fatalf("prepare: %v", err)
			}
			if _, err := svc.SubmitPreparedChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, prepared.TaskID, billingOrderID, 0); err == nil {
				t.Fatal("submit should fail on non-2xx response")
			}
			if hits.Load() != 1 {
				t.Fatalf("upstream create requests=%d, want exactly 1 (no retry/resubmit)", hits.Load())
			}
			stored, _ := generationrepository.NewStore(store).GetTask(prepared.TaskID)
			if stored == nil || stored.Status != taskstate.TaskStatusFailed {
				t.Fatalf("task=%+v, want failed", stored)
			}
			if stored.ProviderDispatchState != tc.wantState {
				t.Fatalf("dispatch=%q, want %q", stored.ProviderDispatchState, tc.wantState)
			}
			if len(outcomes) != 1 {
				t.Fatalf("outcomes=%d, want 1", len(outcomes))
			}
			outcome := outcomes[0]
			if outcome.Review != tc.wantReview {
				t.Fatalf("review=%v, want %v (outcome=%+v)", outcome.Review, tc.wantReview, outcome)
			}
			if !tc.wantReview {
				if outcome.Evidence.SubmissionOutcome != "not_submitted" || !outcome.Evidence.UpstreamFailed {
					t.Fatalf("confirmed rejection evidence=%+v", outcome.Evidence)
				}
			} else if outcome.Evidence.SubmissionOutcome != "unknown" || outcome.Evidence.ProviderSubmitted || outcome.Evidence.UpstreamFailed {
				t.Fatalf("unknown evidence=%+v, must be unknown and not refundable", outcome.Evidence)
			}
		})
	}
}

// P0-6 / L-A1：工作流 Agent 草稿请求 408/409/425/500 必须待核对（unknown），
// 其余 4xx 明确拒绝（含 429 限流）才可退款；每次只发起 1 次请求，不自动换键重发。
func TestWorkflowAgentDraftStatusClassification(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })

	tests := []struct {
		name       string
		status     int
		wantReview bool
		wantState  string
	}{
		{"408", http.StatusRequestTimeout, true, taskstate.DispatchUnknown},
		{"409", http.StatusConflict, true, taskstate.DispatchUnknown},
		{"425", http.StatusTooEarly, true, taskstate.DispatchUnknown},
		{"429", http.StatusTooManyRequests, false, taskstate.DispatchPending},
		{"500", http.StatusInternalServerError, true, taskstate.DispatchUnknown},
		{"400", http.StatusBadRequest, false, taskstate.DispatchPending},
		{"403", http.StatusForbidden, false, taskstate.DispatchPending},
	}
	for index, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":{"message":"upstream error"}}`))
			}))
			defer server.Close()

			store := testdb.OpenTestDB(t)
			pool := outbound.NewPool()
			defer pool.Close()
			outcomes := []WorkflowBillingOutcome{}
			svc := New(store, Deps{
				Pool: pool,
				BuildModelChannelURL: func(channel channelsdto.ChannelRuntime, path string) string {
					return strings.TrimRight(channel.BaseURL, "/") + path
				},
				FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
					outcomes = append(outcomes, outcome)
					return nil
				},
			})
			taskID := "draft-status-" + string(rune('a'+index))
			outcomes = outcomes[:0]
			task := &generationdto.Task{
				ID: taskID, UserID: "u1", IdempotencyKey: taskID, RequestHash: taskID,
				ExecutionKind:     generationdto.ExecutionKindAgentDraft,
				ProviderSubmitKey: "submit-key-" + taskID, ProviderDispatchState: generationdto.ProviderDispatchPending,
				Type: "canvas_text", Status: taskstate.TaskStatusQueued, Prompt: "画一个流程",
				Model: "m-text", LeaseOwner: agentDraftLeaseOwner(taskID),
			}
			if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
				t.Fatal(err)
			}
			order := &BillingOrder{ID: "order-" + taskID, BillingMode: "fixed_request", Capability: "text", Quantity: 1, Status: "running"}
			channel := channelsdto.ChannelRuntime{ID: "ch-text", Name: "text", BaseURL: server.URL, APIKey: "k", APIFormat: "openai", Timeout: 30}

			if _, err := svc.executeAgentDraft(context.Background(), Actor{ID: "u1", Username: "user1"}, channel, "m-text", "画一个流程", nil, task, order, false); err == nil {
				t.Fatal("draft request should fail on non-2xx status")
			}
			if hits.Load() != 1 {
				t.Fatalf("upstream draft requests=%d, want exactly 1", hits.Load())
			}
			stored, _ := generationrepository.NewStore(store).GetTask(taskID)
			if stored == nil || stored.Status != taskstate.TaskStatusFailed {
				t.Fatalf("task=%+v, want failed", stored)
			}
			if stored.ProviderDispatchState != tc.wantState {
				t.Fatalf("dispatch=%q, want %q", stored.ProviderDispatchState, tc.wantState)
			}
			if len(outcomes) != 1 {
				t.Fatalf("outcomes=%d, want 1", len(outcomes))
			}
			outcome := outcomes[0]
			if outcome.Review != tc.wantReview {
				t.Fatalf("review=%v, want %v (outcome=%+v)", outcome.Review, tc.wantReview, outcome)
			}
			if tc.wantReview {
				if outcome.Evidence.SubmissionOutcome != "unknown" || outcome.Evidence.UpstreamFailed || outcome.Evidence.ProviderSubmitted {
					t.Fatalf("unknown evidence=%+v", outcome.Evidence)
				}
			} else if outcome.Evidence.SubmissionOutcome != "not_submitted" || !outcome.Evidence.UpstreamFailed {
				t.Fatalf("confirmed rejection evidence=%+v", outcome.Evidence)
			}
		})
	}
}

// BLK-04：RunningHub 发出上游 HTTP 请求之前必须先通过严格一次性 CAS 持久化 provider_dispatch_state=sending；
// 并发重入或状态冲突直接中止绝不双发，发包中崩溃后预建恢复按 unknown 转 uncertain 绝不静默退款。
func TestRunningHubSubmitPersistsSendingBeforeHTTPAndFencesDuplicateDispatch(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var hits atomic.Int32
	var observedDispatch string
	inFlight := make(chan struct{})
	release := make(chan struct{})
	var taskIDRef string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		// 发出上游 HTTP 请求瞬间，数据库中必须已经持久落盘 provider_dispatch_state=sending。
		row, err := generationrepository.NewStore(store).GetTask(taskIDRef)
		if err == nil && row != nil {
			observedDispatch = row.ProviderDispatchState
		}
		close(inFlight)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"taskId":"rh-live-1"}}`))
	}))
	defer server.Close()

	svc := New(store, Deps{
		SafeProxyHTTPClient: func() *http.Client { return server.Client() },
	})
	channel := channelsdto.ChannelRuntime{ID: "ch-rh-cas", Name: "RH", BaseURL: server.URL, APIKey: "k", APIFormat: "runninghub", Enabled: true}
	row := ChannelModel{ModelKey: "wf-model", Protocol: "runninghub-workflow-image", ProtocolRelease: "1"}
	entry := WorkflowEntry{Provider: "runninghub", Kind: "workflow", WorkflowID: "wf-1", Title: "WF", Capability: "image", Enabled: true, WorkflowJSON: map[string]any{"1": map[string]any{"class_type": "Test", "inputs": map[string]any{}}}}
	input := workflowssvc.WorkflowRunInput{ExpectedCapability: "image", Prompt: "cat", IdempotencyKey: "rh-cas-1", RequestHash: "hash-rh-cas-1"}
	actor := Actor{ID: "u1", Username: "user1"}

	prepared, err := svc.PrepareChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, "order-rh-cas-1", 0)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	taskIDRef = prepared.TaskID

	var wg sync.WaitGroup
	firstErrCh := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := svc.SubmitPreparedChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, prepared.TaskID, "order-rh-cas-1", 0)
		firstErrCh <- err
	}()

	// 等待首个请求真正到达上游，确认数据库已持久化 sending 后，发起并发二次提交。
	<-inFlight
	if observedDispatch != taskstate.DispatchSending {
		close(release)
		t.Fatalf("dispatch state during upstream HTTP = %q, want %q", observedDispatch, taskstate.DispatchSending)
	}
	_, dupErr := svc.SubmitPreparedChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, prepared.TaskID, "order-rh-cas-1", 0)
	if !errors.Is(dupErr, generationrepository.ErrTaskStateConflict) {
		close(release)
		t.Fatalf("duplicate submit while sending err = %v, want ErrTaskStateConflict", dupErr)
	}

	close(release)
	wg.Wait()
	if err := <-firstErrCh; err != nil {
		t.Fatalf("first submit failed: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream create hits = %d, want exactly 1", hits.Load())
	}

	// 另建一单模拟发包已置 sending 后进程崩溃（未落终态），恢复 worker 必须转 Review=true（uncertain）绝不静默退款。
	var recoveredOutcomes []WorkflowBillingOutcome
	recoverSvc := New(store, Deps{
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
			recoveredOutcomes = append(recoveredOutcomes, outcome)
			return nil
		},
	})
	old := time.Now().Add(-10 * time.Minute).UTC()
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{
		ID: "wf-rh-crashed-sending", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: taskstate.TaskStatusQueued, ProviderDispatchState: taskstate.DispatchSending, ProviderSubmitKey: "wf-rh-crashed-sending",
		BillingOrderID: "order-rh-crashed-sending", Model: "wf-model", CreatedAt: old, UpdatedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	recovered, err := recoverSvc.RecoverStalePreparedWorkflowTasks(context.Background(), time.Now().Add(-5*time.Minute))
	if err != nil || recovered != 1 {
		t.Fatalf("recovered=%d err=%v, want 1/nil", recovered, err)
	}
	if len(recoveredOutcomes) != 1 || !recoveredOutcomes[0].Review || recoveredOutcomes[0].Evidence.SubmissionOutcome != "unknown" {
		t.Fatalf("crashed sending recovery outcomes = %+v, want Review=true + unknown (no silent refund)", recoveredOutcomes)
	}
}

// A-M06 对抗测试：RunningHub 参考素材上传失败时，任务绝不能提前置 sending，
// 必须停留在 pending 且账单可自动退款（Review=false），绝不误落 uncertain。
func TestRunningHubUploadFailureStaysPendingAndRefundable(t *testing.T) {
	var createHits atomic.Int32
	var uploadHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/task/openapi/upload":
			uploadHits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"upload gateway down"}`))
		case "/task/openapi/create":
			createHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"taskId":"should-not-happen"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store := testdb.OpenTestDB(t)
	var outcomes []WorkflowBillingOutcome
	svc := New(store, Deps{
		SafeProxyHTTPClient: func() *http.Client { return server.Client() },
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
			outcomes = append(outcomes, outcome)
			return nil
		},
	})
	channel := channelsdto.ChannelRuntime{
		ID: "ch-rh-up", Name: "RH", BaseURL: server.URL, APIKey: "k", UploadAPIKey: "uk", APIFormat: "runninghub", Enabled: true,
	}
	row := ChannelModel{ModelKey: "wf-model", Protocol: "runninghub-workflow-image", ProtocolRelease: "1"}
	entry := WorkflowEntry{
		Provider: "runninghub", Kind: "workflow", WorkflowID: "wf-up", Title: "WF", Capability: "image", Enabled: true,
		Fields: []settingsdto.WorkflowFieldMapping{
			{NodeID: "1", FieldName: "image", FieldType: "image", Required: true, Source: "referenceImage", SourceIndex: 0},
		},
		WorkflowJSON: map[string]any{"1": map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": ""}}},
	}
	input := workflowssvc.WorkflowRunInput{
		ExpectedCapability: "image",
		ReferenceImages:    []string{"data:image/png;base64,iVBORw0KGgo="},
		IdempotencyKey:     "rh-upload-fail-1",
		RequestHash:        "hash-rh-upload-fail-1",
	}
	actor := Actor{ID: "u1", Username: "user1"}
	prepared, err := svc.PrepareChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, "order-rh-up-1", 0)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := svc.SubmitPreparedChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, prepared.TaskID, "order-rh-up-1", 0); err == nil {
		t.Fatal("expected upload failure")
	}
	if uploadHits.Load() != 1 || createHits.Load() != 0 {
		t.Fatalf("uploadHits=%d createHits=%d, want 1/0", uploadHits.Load(), createHits.Load())
	}
	stored, _ := generationrepository.NewStore(store).GetTask(prepared.TaskID)
	if stored == nil || stored.Status != taskstate.TaskStatusFailed {
		t.Fatalf("task=%+v, want failed", stored)
	}
	if stored.ProviderDispatchState != taskstate.DispatchPending {
		t.Fatalf("dispatch=%q, want pending (refundable)", stored.ProviderDispatchState)
	}
	if len(outcomes) != 1 || outcomes[0].Review || outcomes[0].Evidence.SubmissionOutcome != "not_submitted" {
		t.Fatalf("outcomes=%+v, want Review=false + not_submitted (refundable)", outcomes)
	}
}
