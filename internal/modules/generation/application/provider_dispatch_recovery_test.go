package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

type dispatchTestEnv struct {
	t         *testing.T
	store     *gorm.DB
	svc       Service
	adapter   *declarativeProtocolStub
	server    *httptest.Server
	createHit *atomic.Int32
	receipt   atomic.Value // string: accepted / rejected / processing
	pollState atomic.Value // string: processing / completed
	lastKey   atomic.Value
	outcomes  *[]billingdto.TaskSettlementOutcome
	mu        *sync.Mutex
	onCreate  func()
}

func newDispatchTestEnv(t *testing.T) *dispatchTestEnv {
	t.Helper()
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
	env := &dispatchTestEnv{t: t, createHit: &atomic.Int32{}, mu: &sync.Mutex{}}
	env.receipt.Store("accepted")
	env.pollState.Store("processing")
	outcomes := []billingdto.TaskSettlementOutcome{}
	env.outcomes = &outcomes
	env.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1")
		switch {
		case path == "/create":
			if env.onCreate != nil {
				env.onCreate()
			}
			env.createHit.Add(1)
			env.lastKey.Store(strings.TrimSpace(r.Header.Get("X-Test-Submit-Key")))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"up-new","status":"processing"}`))
		case path == "/receipt":
			state, _ := env.receipt.Load().(string)
			payload := map[string]any{"state": state, "id": "up-recovered"}
			if state == "rejected" {
				payload["id"] = ""
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(payload)
		case strings.HasPrefix(path, "/poll/"):
			w.Header().Set("Content-Type", "application/json")
			state, _ := env.pollState.Load().(string)
			id := strings.TrimPrefix(path, "/poll/")
			if state == "completed" {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "completed", "url": "data:image/png;base64,iVBORw0KGgo="})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "processing"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(env.server.Close)
	adapter := &declarativeProtocolStub{
		meta: protocol.Metadata{
			ID: "dispatch-decl", Version: "1.0.0", Enabled: true, Execution: "declarative",
			Categories: []protocol.Capability{protocol.CapabilityImage},
			Poll:       "/poll/{{taskId}}",
		},
		createSpec: func(req protocol.GenerationRequest) (protocol.RequestSpec, error) {
			key, _ := req.Extra["idempotencyKey"].(string)
			return protocol.RequestSpec{Method: "POST", Path: "/create", ContentType: "application/json", Body: map[string]any{"prompt": req.Prompt}, Headers: map[string]string{"X-Test-Submit-Key": key}}, nil
		},
		parseCreate: func([]byte) (protocol.CreateResult, error) {
			return protocol.CreateResult{TaskID: "up-new", Status: protocol.StatusPending, Stage: "processing"}, nil
		},
		buildPoll: func(poll protocol.PollContext) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: "GET", Path: "/poll/" + poll.TaskID}, nil
		},
		parsePoll: func(poll protocol.PollContext, body []byte) (protocol.PollResult, error) {
			var payload struct {
				Status string `json:"status"`
			}
			_ = json.Unmarshal(body, &payload)
			if payload.Status == "completed" {
				return protocol.PollResult{TaskID: poll.TaskID, Status: protocol.StatusSucceeded, Result: &protocol.Result{Images: []protocol.MediaReference{{DataURL: "data:image/png;base64,iVBORw0KGgo=", MIMEType: "image/png"}}}}, nil
			}
			return protocol.PollResult{TaskID: poll.TaskID, Status: protocol.StatusPending, Stage: "processing"}, nil
		},
		receipt: &protocol.ReceiptPolicy{},
		buildReceipt: func(req protocol.GenerationRequest) (protocol.RequestSpec, error) {
			key, _ := req.Extra["idempotencyKey"].(string)
			return protocol.RequestSpec{Method: "GET", Path: "/receipt", Query: map[string][]string{"key": {key}}}, nil
		},
		parseReceipt: func(body []byte) (protocol.ReceiptResult, error) {
			var payload struct {
				State string `json:"state"`
				ID    string `json:"id"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				return protocol.ReceiptResult{}, err
			}
			return protocol.ReceiptResult{State: payload.State, TaskID: payload.ID}, nil
		},
	}
	env.adapter = adapter
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	store := openTestStore(t)
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	env.store = store
	env.svc = New(store, Deps{
		Runtime: RuntimeDeps{
			Pool:             pool,
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
		Billing: BillingDeps{
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				env.mu.Lock()
				defer env.mu.Unlock()
				*env.outcomes = append(*env.outcomes, outcome)
				return nil
			},
		},
		Logs: LogDeps{LogUpstreamCall: func(context.Context, generationdto.TaskLogEntry) {}},
	})
	return env
}

func (e *dispatchTestEnv) input() channelsvc.Input {
	return channelsvc.Input{
		Mode:   "image",
		Prompt: "cat",
		Config: channelsvc.Config{BaseURL: e.server.URL, APIKey: "k", Model: "m", InterfaceType: "dispatch-decl"},
	}
}

func (e *dispatchTestEnv) seedTask(id, owner, submitKey, dispatchState string, lease time.Time) *generationdto.Task {
	e.t.Helper()
	var leasePtr *time.Time
	if !lease.IsZero() {
		leasePtr = &lease
	}
	task := &generationdto.Task{
		ID: id, UserID: "u-dispatch", IdempotencyKey: id, RequestHash: id,
		Type: "canvas_image", Provider: "dispatch-decl", Status: taskstate.TaskStatusRunning,
		ProviderSubmitKey: submitKey, ProviderDispatchState: dispatchState,
		LeaseOwner: owner, LeaseExpiresAt: leasePtr, BillingOrderID: "order-" + id, RouteRun: 1,
	}
	if err := generationrepository.NewStore(e.store).CreateTask(task); err != nil {
		e.t.Fatal(err)
	}
	return task
}

func (e *dispatchTestEnv) ctxWithTask(task *generationdto.Task, owner string) context.Context {
	ctx := channelsvc.WithProtocolRegistry(context.Background(), mustRegistry(e.t, e.adapter))
	ctx = context.WithValue(ctx, generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task, LeaseOwner: owner})
	return ctx
}

func mustRegistry(t *testing.T, adapter protocol.Adapter) *protocol.Registry {
	t.Helper()
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func channelsdtoFromInput(input channelsvc.Input) channelsdto.ChannelRuntime {
	return channelsdto.ChannelRuntime{ID: input.Config.ChannelID, BaseURL: input.Config.BaseURL, APIKey: input.Config.APIKey}
}

// 已受理但丢回包：sending 无 provider ID 的任务恢复时按幂等键查回执，绑定真实上游任务号并回查，不重发创建请求。
func TestDispatchRecoveryUsesReceiptWhenProviderIDLost(t *testing.T) {
	env := newDispatchTestEnv(t)
	task := env.seedTask("task-lost-reply", "worker-recover", "submit-key-lost", generationdto.ProviderDispatchSending, time.Now().Add(time.Minute))
	ctx := env.ctxWithTask(task, "worker-recover")
	channel := channelsdtoFromInput(env.input())
	retry, err := env.svc.reconcileUncertainProviderDispatch(ctx, task, "worker-recover", channel, generationsvc.TaskExecEnvelope{Mode: "image", ModelKey: "m"}, "image", env.input())
	if err != nil || retry {
		t.Fatalf("reconcile retry=%v err=%v", retry, err)
	}
	if env.createHit.Load() != 0 {
		t.Fatalf("recovery must not resend create, hits=%d", env.createHit.Load())
	}
	stored, err := generationrepository.NewStore(env.store).GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatal(err)
	}
	if stored.ProviderRequestID != "up-recovered" || stored.ProviderDispatchState != generationdto.ProviderDispatchAccepted || stored.LeaseOwner != "" {
		t.Fatalf("recovered task=%+v", stored)
	}
}

// 明确未受理：恢复核对确认 rejected 后换新提交键并回退 pending，随后重试发送使用新键，旧键不重发。
func TestDispatchRecoveryRetriesOnlyConfirmedRejected(t *testing.T) {
	env := newDispatchTestEnv(t)
	env.receipt.Store("rejected")
	task := env.seedTask("task-rejected-reply", "worker-recover", "submit-key-old", generationdto.ProviderDispatchSending, time.Now().Add(time.Minute))
	ctx := env.ctxWithTask(task, "worker-recover")
	channel := channelsdtoFromInput(env.input())
	retry, err := env.svc.reconcileUncertainProviderDispatch(ctx, task, "worker-recover", channel, generationsvc.TaskExecEnvelope{Mode: "image", ModelKey: "m"}, "image", env.input())
	if err != nil || !retry {
		t.Fatalf("reconcile retry=%v err=%v", retry, err)
	}
	if task.ProviderDispatchState != generationdto.ProviderDispatchPending || task.ProviderSubmitKey == "" || task.ProviderSubmitKey == "submit-key-old" {
		t.Fatalf("rejected task not reset: %+v", task)
	}
	stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
	if stored.ProviderDispatchState != generationdto.ProviderDispatchPending || stored.ProviderSubmitKey != task.ProviderSubmitKey {
		t.Fatalf("stored reset=%+v", stored)
	}
	if env.createHit.Load() != 0 {
		t.Fatalf("recovery itself must not send create")
	}
	if err := env.svc.ensureProviderDispatchSending(env.store, ctx); err != nil {
		t.Fatalf("ensure sending retry: %v", err)
	}
	req := protocolRequestFromInput(env.input())
	if req.Extra == nil {
		req.Extra = map[string]any{}
	}
	req.Extra["idempotencyKey"] = task.ProviderSubmitKey
	if err := env.svc.uploadProtocolMedia(env.store, ctx, env.input(), generationsvc.ProtocolTransportFromInput(env.input()), env.adapter, &req); err != nil {
		t.Fatal(err)
	}
	spec, err := env.adapter.BuildCreate(ctx, protocol.RequestContext{BaseURL: env.server.URL, Request: req})
	if err != nil {
		t.Fatal(err)
	}
	createCtx := generationsvc.WithProviderRequestKind(ctx, requestKindCreate)
	if _, err := env.svc.executeProtocolRequest(env.store, createCtx, generationsvc.ProtocolTransportFromInput(env.input()), spec); err != nil {
		t.Fatal(err)
	}
	if env.createHit.Load() != 1 || env.lastKey.Load() != task.ProviderSubmitKey {
		t.Fatalf("retry create hits=%d key=%v want key=%s", env.createHit.Load(), env.lastKey.Load(), task.ProviderSubmitKey)
	}
}

// 无法确认（无回执能力/缺少提交键）：绝不重发，写 failed + unknown 证据并让账单 Finalize 走 review/uncertain。
func TestDispatchRecoveryUnknownKeepsUncertainAndNeverResends(t *testing.T) {
	env := newDispatchTestEnv(t)
	noReceiptAdapter := &declarativeProtocolStub{
		meta: protocol.Metadata{ID: "dispatch-no-receipt", Version: "1.0.0", Enabled: true, Execution: "declarative", Categories: []protocol.Capability{protocol.CapabilityImage}},
		createSpec: func(protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: "POST", Path: "/create", ContentType: "application/json"}, nil
		},
		parseCreate: func([]byte) (protocol.CreateResult, error) {
			return protocol.CreateResult{TaskID: "up-x", Status: protocol.StatusPending}, nil
		},
	}
	task := env.seedTask("task-unknown-reply", "worker-recover", "submit-key-unknown", generationdto.ProviderDispatchSending, time.Now().Add(time.Minute))
	ctx := channelsvc.WithProtocolRegistry(context.Background(), mustRegistry(t, noReceiptAdapter))
	ctx = context.WithValue(ctx, generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task, LeaseOwner: "worker-recover"})
	input := env.input()
	input.Config.InterfaceType = "dispatch-no-receipt"
	channel := channelsdtoFromInput(input)
	retry, err := env.svc.reconcileUncertainProviderDispatch(ctx, task, "worker-recover", channel, generationsvc.TaskExecEnvelope{Mode: "image", ModelKey: "m"}, "image", input)
	if err != nil || retry {
		t.Fatalf("unknown reconcile retry=%v err=%v", retry, err)
	}
	if env.createHit.Load() != 0 {
		t.Fatalf("unknown recovery must not resend create, hits=%d", env.createHit.Load())
	}
	stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != generationdto.ProviderDispatchUnknown || stored.ProviderRequestID != "" {
		t.Fatalf("unknown task=%+v", stored)
	}
	if len(*env.outcomes) != 1 {
		t.Fatalf("finalize outcomes=%+v", *env.outcomes)
	}
	outcome := (*env.outcomes)[0]
	if outcome.Status != billingdto.TaskOutcomeFailed || !outcome.Review || outcome.Evidence.SubmissionOutcome != billingdto.SubmissionOutcomeUnknown {
		t.Fatalf("unknown outcome=%+v", outcome)
	}
}

// 写发送状态失败不得继续请求上游；失租返回冲突且不得切线/写终态。
func TestDispatchSendingWriteFailureAndLostLeaseBlockUpstream(t *testing.T) {
	env := newDispatchTestEnv(t)
	task := env.seedTask("task-write-fail", "worker-write", "submit-key-write", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
	ctx := env.ctxWithTask(task, "worker-write")
	const callbackName = "test_fail_dispatch_state_write"
	if err := env.store.Callback().Update().Before("gorm:update").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "tasks" {
			_ = tx.AddError(errors.New("injected dispatch state write failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, env.input(), env.adapter); err == nil {
		t.Fatal("expected sending state write failure")
	}
	_ = env.store.Callback().Update().Remove(callbackName)
	if env.createHit.Load() != 0 {
		t.Fatalf("upstream create called after state write failure, hits=%d", env.createHit.Load())
	}

	lost := env.seedTask("task-lost-lease", "worker-new", "submit-key-lost", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
	lostTask := *lost
	lostTask.LeaseOwner = "worker-old"
	lostCtx := env.ctxWithTask(&lostTask, "worker-old")
	if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, lostCtx, env.input(), env.adapter); !errors.Is(err, generationrepository.ErrTaskStateConflict) {
		t.Fatalf("lost lease err=%v want ErrTaskStateConflict", err)
	}
	if env.createHit.Load() != 0 {
		t.Fatalf("upstream create called after lease loss, hits=%d", env.createHit.Load())
	}
	storedLost, _ := generationrepository.NewStore(env.store).GetTask(lost.ID)
	if storedLost.Status != taskstate.TaskStatusRunning || storedLost.LeaseOwner != "worker-new" || storedLost.ProviderDispatchState != generationdto.ProviderDispatchPending {
		t.Fatalf("lost lease task mutated: %+v", storedLost)
	}
}

// 发送前持久化 sending 的真实顺序：上游收到创建请求时数据库已是 sending + 提交键。
func TestDispatchPersistsSendingBeforeUpstreamRequest(t *testing.T) {
	env := newDispatchTestEnv(t)
	task := env.seedTask("task-order-check", "worker-order", "submit-key-order", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
	ctx := env.ctxWithTask(task, "worker-order")
	var stateAtRequest, keyAtRequest string
	env.onCreate = func() {
		stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
		if stored != nil {
			stateAtRequest, keyAtRequest = stored.ProviderDispatchState, stored.ProviderSubmitKey
		}
	}
	_, created, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, env.input(), env.adapter)
	if err != nil {
		t.Fatal(err)
	}
	if created.TaskID != "up-new" {
		t.Fatalf("created=%+v", created)
	}
	if stateAtRequest != generationdto.ProviderDispatchSending || keyAtRequest != "submit-key-order" {
		t.Fatalf("upstream saw dispatch state=%q key=%q", stateAtRequest, keyAtRequest)
	}
	stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
	if stored == nil || stored.ProviderDispatchState != generationdto.ProviderDispatchSending || env.createHit.Load() != 1 {
		t.Fatalf("dispatch state not persisted: stored=%+v hits=%d", stored, env.createHit.Load())
	}
}

// 关停重启：sending 无上游 ID 的任务释放租约后保持 running 并立即可恢复，不回到 queued 重排重发。
func TestDispatchWorkerShutdownKeepsSendingForRecovery(t *testing.T) {
	env := newDispatchTestEnv(t)
	task := env.seedTask("task-shutdown-sending", "worker-old", "submit-key-shutdown", generationdto.ProviderDispatchSending, time.Now().Add(time.Minute))
	repo := generationrepository.NewStore(env.store)
	if err := repo.ReleaseTaskForWorkerShutdown(task.ID, "worker-old"); err != nil {
		t.Fatal(err)
	}
	released, _ := repo.GetTask(task.ID)
	if released.Status != taskstate.TaskStatusRunning || released.LeaseOwner != "" || released.NextPollAt == nil || released.ProviderDispatchState != generationdto.ProviderDispatchSending {
		t.Fatalf("shutdown released=%+v", released)
	}
	claimed, err := repo.ClaimNextTask("worker-restart", time.Minute)
	if err != nil || claimed == nil || claimed.ID != task.ID {
		t.Fatalf("claim after restart=%+v err=%v", claimed, err)
	}
	if claimed.ProviderDispatchState != generationdto.ProviderDispatchSending || claimed.ProviderSubmitKey != "submit-key-shutdown" {
		t.Fatalf("restart claim lost dispatch=%+v", claimed)
	}
	ctx := env.ctxWithTask(claimed, "worker-restart")
	channel := channelsdtoFromInput(env.input())
	retry, err := env.svc.reconcileUncertainProviderDispatch(ctx, claimed, "worker-restart", channel, generationsvc.TaskExecEnvelope{Mode: "image", ModelKey: "m"}, "image", env.input())
	if err != nil || retry || env.createHit.Load() != 0 {
		t.Fatalf("restart recovery retry=%v err=%v createHits=%d", retry, err, env.createHit.Load())
	}
	stored, _ := repo.GetTask(task.ID)
	if stored.ProviderRequestID != "up-recovered" || stored.ProviderDispatchState != generationdto.ProviderDispatchAccepted {
		t.Fatalf("restart recovered=%+v", stored)
	}
}

// 并发领取同一任务只有一方成功，另一方不得重复执行。
func TestDispatchConcurrentClaimOnlyOneWinner(t *testing.T) {
	env := newDispatchTestEnv(t)
	task := env.seedTask("task-concurrent-claim", "", "", generationdto.ProviderDispatchPending, time.Time{})
	if err := env.store.Model(&generationmodel.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
		"status": taskstate.TaskStatusQueued, "lease_owner": "", "lease_expires_at": nil, "next_poll_at": nil,
	}).Error; err != nil {
		t.Fatal(err)
	}
	repo := generationrepository.NewStore(env.store)
	var winners atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			claimed, err := repo.ClaimNextTask("worker-claim-"+string(rune('a'+index)), time.Minute)
			if err != nil {
				errs <- err
				return
			}
			if claimed != nil && claimed.ID == task.ID {
				winners.Add(1)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent claim error: %v", err)
	}
	if winners.Load() != 1 {
		t.Fatalf("claim winners=%d want 1", winners.Load())
	}
}

// 旧代次迟到：持有旧 owner 的代次不能写成功/失败终态，也不触发退款或覆盖结果。
func TestStaleDispatcherCannotWriteTerminalState(t *testing.T) {
	env := newDispatchTestEnv(t)
	task := env.seedTask("task-stale-owner", "worker-new", "submit-key-stale", generationdto.ProviderDispatchAccepted, time.Now().Add(time.Minute))
	oldTask := *task
	oldTask.LeaseOwner = "worker-old"
	out := map[string]any{"mode": "text", "text": "迟到的模型结果"}
	err := env.svc.completeUnifiedTextTask(context.Background(), &oldTask, "worker-old", out, nil)
	if !errors.Is(err, generationrepository.ErrTaskStateConflict) {
		t.Fatalf("stale success err=%v want ErrTaskStateConflict", err)
	}
	stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusRunning || stored.ResultJSON != "" || stored.LeaseOwner != "worker-new" {
		t.Fatalf("stale success mutated task: %+v", stored)
	}
	_ = env.svc.failUnifiedTask(context.Background(), &oldTask, "worker-old", errors.New("迟到的失败"))
	stored, _ = generationrepository.NewStore(env.store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusRunning || stored.LeaseOwner != "worker-new" {
		t.Fatalf("stale failure mutated task: %+v", stored)
	}
	if len(*env.outcomes) != 0 {
		t.Fatalf("stale owner finalized billing: %+v", *env.outcomes)
	}
}

// worker 领取到 sending 无上游 ID 的任务时进入核对而非重发：无回执能力则收敛为 unknown + uncertain，创建请求为 0。
func TestWorkerProcessSendingTaskWithoutProviderIDDoesNotResubmit(t *testing.T) {
	env := newDispatchTestEnv(t)
	env.adapter.receipt = nil
	digest := strings.Repeat("ab", 32)
	registry, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(env.adapter); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterRelease("dispatch-family", "1.0.0", digest, true, true, []protocol.Adapter{env.adapter}, nil); err != nil {
		t.Fatal(err)
	}
	channelID := "ch-dispatch-worker"
	profile := channelsvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "profile-dispatch")
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	channel := channelsdto.ChannelRuntime{ID: channelID, Name: "dispatch", BaseURL: env.server.URL, APIKey: "k", Enabled: true}
	row := ChannelModel{
		ID: "cm-dispatch-worker", ChannelID: channelID, ModelKey: "dispatch-model", ProviderModelKey: "profile-dispatch",
		Capability: "image", Protocol: "dispatch-decl", ProtocolRelease: digest, Enabled: true,
		PriceVersion: 1, CapabilityVersion: 1, CapabilityConfigJSON: string(profileJSON),
	}
	var outcomes []billingdto.TaskSettlementOutcome
	svc := New(env.store, Deps{
		Channels: ChannelDeps{
			GetModelChannel: func(_ *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
				return channel, id == channelID, nil
			},
			AcquireModelChannel: func(_ context.Context, _ *gorm.DB, id string, _ channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				return channel, id == channelID, nil
			},
			GetChannelModel: func(_ *gorm.DB, cid, mk string) (ChannelModel, bool, error) {
				return row, cid == channelID && mk == row.ModelKey, nil
			},
			ResolveStoredChannelModelCapability: func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{}, nil
			},
			BuildChannelModelProtocolBinding: func(*gorm.DB, channelsdto.ChannelRuntime, string) (string, string) {
				return "dispatch-decl", digest
			},
			ChannelMediaTransport: func(*gorm.DB, string) (*channelsvc.ReferenceMediaTransport, error) {
				return &channelsvc.ReferenceMediaTransport{}, nil
			},
		},
		Logs: LogDeps{LogUpstreamCall: func(context.Context, generationdto.TaskLogEntry) {}},
		Runtime: RuntimeDeps{
			Pool:             env.svc.deps.Runtime.Pool,
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
		Billing: BillingDeps{
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				outcomes = append(outcomes, outcome)
				return nil
			},
		},
	})
	input := map[string]any{
		"mode": "image", "prompt": "cat",
		"config": map[string]any{
			"channelId": channelID, "model": row.ModelKey, "interfaceType": "dispatch-decl",
			"protocolRelease": digest, "priceRevision": int64(1), "profileRevision": int64(1), "providerModelKey": "profile-dispatch",
		},
	}
	task, err := svc.enqueueUnifiedGenerationTask(enqueueTaskInput{
		Ctx: context.Background(), Actor: Actor{ID: "u-worker"},
		Req:      generationsvc.CreateTaskRequest{Type: "canvas_image", Prompt: "cat", IdempotencyKey: "worker-dispatch-1", ClientTaskID: "client-worker-1"},
		TaskType: "canvas_image", Mode: "image", ModelKey: row.ModelKey, Channel: channel, Row: row, Input: input, OrderID: "order-worker",
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if strings.TrimSpace(task.ProviderSubmitKey) == "" {
		t.Fatalf("missing submit key: %+v", task)
	}
	expires := time.Now().Add(time.Minute)
	if err := env.store.Model(&generationmodel.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
		"status": taskstate.TaskStatusRunning, "lease_owner": "worker-w", "lease_expires_at": expires,
		"provider_dispatch_state": generationdto.ProviderDispatchSending, "provider_request_id": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
	ctx := channelsvc.WithProtocolRegistry(context.Background(), registry)
	ctx = context.WithValue(ctx, generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: stored, LeaseOwner: "worker-w"})
	if err := svc.processCanvasGenerationTask(ctx, stored, "worker-w"); err != nil {
		t.Fatalf("process sending task: %v", err)
	}
	if env.createHit.Load() != 0 {
		t.Fatalf("worker resubmitted sending task without receipt, hits=%d", env.createHit.Load())
	}
	after, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
	if after.Status != taskstate.TaskStatusFailed || after.ProviderDispatchState != generationdto.ProviderDispatchUnknown {
		t.Fatalf("worker task=%+v", after)
	}
	if len(outcomes) != 1 || !outcomes[0].Review || outcomes[0].Evidence.SubmissionOutcome != billingdto.SubmissionOutcomeUnknown {
		t.Fatalf("worker outcomes=%+v", outcomes)
	}
}

type failingUploadProtocolAdapter struct {
	*declarativeProtocolStub
	uploadErr error
}

func (a failingUploadProtocolAdapter) UploadKinds() []string { return []string{"image"} }
func (a failingUploadProtocolAdapter) BuildUpload(context.Context, protocol.RequestContext, protocol.MediaReference) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, a.uploadErr
}
func (a failingUploadProtocolAdapter) ParseUpload(context.Context, []byte) (string, error) {
	return "", nil
}

// W3-07：前置媒体上传或本地请求构建失败时，任务不得提前进入 sending 状态，应仍停留在 pending 且允许安全切线或退款。
func TestDeclarativeExecutorPreUploadFailureStaysPendingAndSwitchable(t *testing.T) {
	t.Run("media upload failure keeps pending", func(t *testing.T) {
		env := newDispatchTestEnv(t)
		task := env.seedTask("task-pre-upload-fail", "worker-u", "submit-key-pre-upload", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
		if err := env.store.Model(&generationmodel.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
			"logical_model_id": "lm-pre-upload",
			"route_id":         "route-1",
		}).Error; err != nil {
			t.Fatal(err)
		}
		task.LogicalModelID = "lm-pre-upload"
		task.RouteID = "route-1"
		adapter := failingUploadProtocolAdapter{
			declarativeProtocolStub: env.adapter,
			uploadErr:               errors.New("upload media pre-flight failed"),
		}
		input := env.input()
		input.ReferenceImages = []channelsvc.Media{{DataURL: "data:image/png;base64,iVBORw0KGgo=", MimeType: "image/png"}}
		ctx := channelsvc.WithProtocolRegistry(context.Background(), mustRegistry(t, adapter))
		ctx = context.WithValue(ctx, generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task, LeaseOwner: "worker-u"})
		if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, input, adapter); err == nil {
			t.Fatal("expected pre-upload failure")
		}
		if env.createHit.Load() != 0 {
			t.Fatalf("upstream create should not be called on upload failure, hits=%d", env.createHit.Load())
		}
		stored, err := generationrepository.NewStore(env.store).GetTask(task.ID)
		if err != nil || stored == nil {
			t.Fatalf("reload task: %v", err)
		}
		if stored.ProviderDispatchState != generationdto.ProviderDispatchPending {
			t.Fatalf("expected provider_dispatch_state=pending after upload failure, got %q", stored.ProviderDispatchState)
		}
		if !canAttemptTaskRouteSwitch(stored) {
			t.Fatalf("task failed before upstream request must remain route-switchable: %+v", stored)
		}
	})

	t.Run("build create failure keeps pending", func(t *testing.T) {
		env := newDispatchTestEnv(t)
		task := env.seedTask("task-build-fail", "worker-b", "submit-key-build", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
		if err := env.store.Model(&generationmodel.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
			"logical_model_id": "lm-build",
			"route_id":         "route-1",
		}).Error; err != nil {
			t.Fatal(err)
		}
		task.LogicalModelID = "lm-build"
		task.RouteID = "route-1"
		badAdapter := *env.adapter
		badAdapter.createSpec = func(protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{}, errors.New("local build validation failed")
		}
		ctx := env.ctxWithTask(task, "worker-b")
		if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, env.input(), &badAdapter); err == nil {
			t.Fatal("expected build create failure")
		}
		if env.createHit.Load() != 0 {
			t.Fatalf("upstream create should not be called on build failure, hits=%d", env.createHit.Load())
		}
		stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
		if stored.ProviderDispatchState != generationdto.ProviderDispatchPending || !canAttemptTaskRouteSwitch(stored) {
			t.Fatalf("build failure must keep task pending & switchable: %+v", stored)
		}
	})
}

// TestProtocolExecutorPreflightFailuresNeverPersistSending 验证 ensureProviderDispatchSending
// 已下沉至 spec.Validate → protocolRequestBody → ValidateOutboundURL → ApplyProtocolAuth 全部成功之后、
// httpClient.Do 前一行：任一前置校验失败必须保持 pending 且不发包；全部通过后发包前 DB 已落 sending。
func TestProtocolExecutorPreflightFailuresNeverPersistSending(t *testing.T) {
	t.Run("spec.Validate 失败保持 pending", func(t *testing.T) {
		env := newDispatchTestEnv(t)
		task := env.seedTask("task-preflight-spec", "worker-p1", "submit-key-p1", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
		badAdapter := *env.adapter
		badAdapter.createSpec = func(protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: "", Path: "/create"}, nil
		}
		ctx := env.ctxWithTask(task, "worker-p1")
		if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, env.input(), &badAdapter); err == nil {
			t.Fatal("expected spec.Validate failure")
		}
		stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
		if stored.ProviderDispatchState != generationdto.ProviderDispatchPending || env.createHit.Load() != 0 {
			t.Fatalf("spec.Validate failure must stay pending without hitting upstream: state=%q hits=%d", stored.ProviderDispatchState, env.createHit.Load())
		}
	})

	t.Run("protocolRequestBody 失败保持 pending", func(t *testing.T) {
		env := newDispatchTestEnv(t)
		task := env.seedTask("task-preflight-body", "worker-p2", "submit-key-p2", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
		badAdapter := *env.adapter
		badAdapter.createSpec = func(protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{Method: "POST", Path: "/create", ContentType: "text/xml", Body: "<x/>"}, nil
		}
		ctx := env.ctxWithTask(task, "worker-p2")
		if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, env.input(), &badAdapter); err == nil {
			t.Fatal("expected protocolRequestBody failure")
		}
		stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
		if stored.ProviderDispatchState != generationdto.ProviderDispatchPending || env.createHit.Load() != 0 {
			t.Fatalf("protocolRequestBody failure must stay pending without hitting upstream: state=%q hits=%d", stored.ProviderDispatchState, env.createHit.Load())
		}
	})

	t.Run("ValidateOutboundURL SSRF 拦截保持 pending", func(t *testing.T) {
		env := newDispatchTestEnv(t)
		task := env.seedTask("task-preflight-ssrf", "worker-p3", "submit-key-p3", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
		input := env.input()
		input.Config.BaseURL = "http://169.254.169.254/latest"
		ctx := env.ctxWithTask(task, "worker-p3")
		if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, input, env.adapter); err == nil {
			t.Fatal("expected ValidateOutboundURL failure")
		}
		stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
		if stored.ProviderDispatchState != generationdto.ProviderDispatchPending || env.createHit.Load() != 0 {
			t.Fatalf("ValidateOutboundURL failure must stay pending without hitting upstream: state=%q hits=%d", stored.ProviderDispatchState, env.createHit.Load())
		}
	})

	t.Run("ApplyProtocolAuth 失败保持 pending", func(t *testing.T) {
		env := newDispatchTestEnv(t)
		task := env.seedTask("task-preflight-auth", "worker-p4", "submit-key-p4", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
		badAdapter := *env.adapter
		badAdapter.createSpec = func(protocol.GenerationRequest) (protocol.RequestSpec, error) {
			return protocol.RequestSpec{
				Method: "POST", Path: "/create", ContentType: "application/json",
				Body: map[string]any{"prompt": "cat"},
				Auth: protocol.ManifestAuth{Type: "unsupported-auth-driver"},
			}, nil
		}
		ctx := env.ctxWithTask(task, "worker-p4")
		if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, env.input(), &badAdapter); err == nil {
			t.Fatal("expected ApplyProtocolAuth failure")
		}
		stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
		if stored.ProviderDispatchState != generationdto.ProviderDispatchPending || env.createHit.Load() != 0 {
			t.Fatalf("ApplyProtocolAuth failure must stay pending without hitting upstream: state=%q hits=%d", stored.ProviderDispatchState, env.createHit.Load())
		}
	})

	t.Run("全部前置校验通过后在 httpClient.Do 前一行落 sending", func(t *testing.T) {
		env := newDispatchTestEnv(t)
		task := env.seedTask("task-preflight-ok", "worker-p5", "submit-key-p5", generationdto.ProviderDispatchPending, time.Now().Add(time.Minute))
		stateSeenOnWire := ""
		env.onCreate = func() {
			stored, _ := generationrepository.NewStore(env.store).GetTask(task.ID)
			if stored != nil {
				stateSeenOnWire = stored.ProviderDispatchState
			}
		}
		ctx := env.ctxWithTask(task, "worker-p5")
		if _, _, err := env.svc.executeDeclarativeProtocolCreate(env.store, ctx, env.input(), env.adapter); err != nil {
			t.Fatalf("expected create to succeed, got %v", err)
		}
		if stateSeenOnWire != generationdto.ProviderDispatchSending {
			t.Fatalf("DB must already be sending when HTTP request arrives, got %q", stateSeenOnWire)
		}
	})
}
