package application

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestTaskQueryResponseAndCancelFlow(t *testing.T) {
	store := database.OpenTestDB(t)
	finalized := []string{}
	var notified []string

	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(store *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				if orderID == "order-1" {
					return &generationdto.BillingOrderView{
						ID: "order-1", UserID: "u1", TaskID: "t1", Capability: "image", Status: "settled",
						AmountMicrocredits: 100, ReservedAmountMicrocredits: 100, ActualAmountMicrocredits: 80,
					}, nil
				}
				return nil, nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				finalized = append(finalized, orderID+":"+outcome.Status)
				return nil
			},
		},
		Runtime: RuntimeDeps{
			NotifyTerminal: func(taskID string, terminal bool) {
				if terminal {
					notified = append(notified, taskID)
				}
			},
			WorkflowTaskID: func(userID, kind, id string) string { return "wf-" + kind + "-" + userID + "-" + id },
		},
	})

	t1 := &generationdto.Task{
		ID: "t1", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusQueued,
		Prompt: strings.Repeat("长", 600), BillingOrderID: "order-1",
		InputJSON:  `{"source":"canvas","sourceId":"proj-1","nodeId":"n1","batchId":"b1","batchIndex":1,"batchCount":3,"_exec":{"source":"canvas","sourceId":"proj-1","nodeId":"n1"}}`,
		ResultJSON: `{"mode":"image","media":[{"mediaType":"image","storageKey":"resource:r1"}],"response":"hidden","url":"hidden"}`,
	}
	t2 := &generationdto.Task{
		ID: "t2", UserID: "u1", Type: "video", Status: taskstate.TaskStatusQueued,
		InputJSON: `{"source":"video-workbench","_exec":{"source":"video-workbench"}}`,
	}
	t3 := &generationdto.Task{ID: "t3", UserID: "u2", Type: "canvas_image", Status: taskstate.TaskStatusQueued}
	for _, task := range []*generationdto.Task{t1, t2, t3} {
		if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
			t.Fatal(err)
		}
	}

	summary := svc.TaskSummaryForOutput(t1)
	if summary.Billing == nil || summary.Billing.Status != "settled" || summary.Billing.ChargedMicrocredits == nil || *summary.Billing.ChargedMicrocredits != 80 {
		t.Fatalf("billing summary=%+v", summary.Billing)
	}
	if len([]rune(summary.Prompt)) > generationsvc.TaskSummaryPromptRuneLimit {
		t.Fatalf("prompt not truncated: %d", len([]rune(summary.Prompt)))
	}
	if len(summary.Outputs) != 1 || summary.Outputs[0].ProviderArtifactRef != "resource:r1" {
		t.Fatalf("outputs=%+v", summary.Outputs)
	}
	if strings.Contains(summary.ResultJSON, "hidden") || strings.Contains(summary.ResultJSON, `"url"`) {
		t.Fatalf("result leaked response/url: %s", summary.ResultJSON)
	}
	if summary.ClientContext == nil || summary.ClientContext.NodeID != "n1" || summary.ClientContext.BatchID != "b1" || summary.ClientContext.BatchCount != 3 {
		t.Fatalf("clientContext=%+v", summary.ClientContext)
	}

	list, err := svc.ListTasksPublic(generationdto.TaskListQuery{UserID: "u1", Types: []string{"video"}, Sources: []string{"video-workbench"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "t2" {
		t.Fatalf("list=%+v", list)
	}
	batch, err := svc.BatchTasksPublic(generationdto.TaskBatchQuery{UserID: "u1", IDs: []string{"t1", "t3", " "}})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch) != 1 || batch[0].ID != "t1" {
		t.Fatalf("batch=%+v", batch)
	}
	activeList, err := svc.ListTasksPublic(generationdto.TaskListQuery{UserID: "u1", ActiveOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(activeList) != 2 || activeList[0].ID != "t2" || activeList[1].ID != "t1" {
		t.Fatalf("activeList=%+v", activeList)
	}
	// activeOnly 与 status 取交集：succeeded 不属于进行中状态，结果必须为空。
	intersected, err := svc.ListTasksPublic(generationdto.TaskListQuery{UserID: "u1", ActiveOnly: true, Statuses: []string{"succeeded"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(intersected) != 0 {
		t.Fatalf("intersected=%+v", intersected)
	}
	if _, err := svc.ListTasksPublic(generationdto.TaskListQuery{UserID: "u1", Statuses: []string{"bogus"}}); err == nil {
		t.Fatal("expected invalid status error")
	}
	failedList, err := svc.ListTasksPublic(generationdto.TaskListQuery{UserID: "u1", Types: []string{"video"}, Statuses: []string{"failed"}})
	if err != nil || len(failedList) != 0 {
		t.Fatalf("failedList=%+v err=%v", failedList, err)
	}

	got, err := svc.GetTask(context.Background(), Actor{ID: "u1"}, "t1")
	if err != nil || got.Type != "canvas_image" || got.Task.ID != "t1" {
		t.Fatalf("get=%+v err=%v", got, err)
	}
	if _, err := svc.GetTask(context.Background(), Actor{ID: "u2"}, "t1"); err == nil {
		t.Fatal("expected ownership rejection")
	}

	// 取消排队任务：状态转 cancelled 并退款。
	if err := svc.CancelTask(Actor{ID: "u1"}, "t2"); err != nil {
		t.Fatal(err)
	}
	cancelled, _ := generationrepository.NewStore(store).GetTask("t2")
	if cancelled.Status != taskstate.TaskStatusCancelled {
		t.Fatalf("status=%s", cancelled.Status)
	}
	if err := generationrepository.NewStore(store).DeleteTaskForUser("u1", "t2"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteTaskPublic("u1", "t2"); err != nil {
		t.Fatalf("repeat hide should be idempotent: %v", err)
	}
	hidden, err := generationrepository.NewStore(store).GetTask("t2")
	if err != nil || hidden == nil || hidden.UserHiddenAt == nil {
		t.Fatalf("hidden task=%+v err=%v", hidden, err)
	}

	// StopCanvasTask 通过 client_task_id 定位工作流任务，不再按 wf- 前缀推导 ID。
	wf := &generationdto.Task{ID: "wf-video-server-1", UserID: "u1", ClientTaskID: "client-1", ExecutionKind: generationdto.ExecutionKindWorkflow, Type: "canvas_text", Status: taskstate.TaskStatusQueued, BillingOrderID: "order-wf"}
	if err := generationrepository.NewStore(store).CreateTask(wf); err != nil {
		t.Fatal(err)
	}
	stopped, err := svc.StopCanvasTask(generationdto.CanvasTaskStopInput{UserID: "u1", Kind: "video", ID: "client-1", Workflow: true, Source: "video-workbench"})
	if err != nil || !stopped {
		t.Fatalf("stopped=%v err=%v", stopped, err)
	}
	if len(finalized) != 1 || finalized[0] != "order-wf:cancelled" {
		t.Fatalf("expected cancelled finalize for order-wf, finalized=%v", finalized)
	}
	if len(notified) == 0 || notified[len(notified)-1] != wf.ID {
		t.Fatalf("notified=%v", notified)
	}
	if _, err := svc.StopCanvasTask(generationdto.CanvasTaskStopInput{UserID: "u1", Kind: "image", ID: "x", Source: "other"}); err == nil {
		t.Fatal("expected unsupported source error")
	}
}

func TestRecoverTaskMediaRequeuesAndChecksOrder(t *testing.T) {
	store := database.OpenTestDB(t)
	prevKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "test-generation-media-secret"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prevKey })
	wakes := 0
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				if orderID == "order-media" {
					return &generationdto.BillingOrderView{ID: orderID, UserID: "u1", TaskID: "task-media", Status: "running"}, nil
				}
				return nil, nil
			},
		},
		Runtime: RuntimeDeps{
			Wake: func() { wakes++ },
		},
	})
	expires := time.Now().Add(time.Minute)
	task := &generationdto.Task{
		ID: "task-media", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-1", LeaseExpiresAt: &expires, BillingOrderID: "order-media", RouteRun: 1,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	refs := []protocol.MediaReference{{URL: "https://cdn.example/a.png", MIMEType: "image/png"}}
	if err := generationsvc.SaveDeclarativeMediaCheckpoint(store, task, "image", refs); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).MarkTaskFailed(task.ID, "worker-1", "保存失败"); err != nil {
		t.Fatal(err)
	}
	requeued, err := svc.RecoverTaskMedia(generationdto.MediaRecoveryInput{UserID: "u1", TaskID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	if requeued.Status != taskstate.TaskStatusQueued || wakes != 1 {
		t.Fatalf("requeued=%+v wakes=%d", requeued, wakes)
	}
	checkpoint, err := generationsvc.DecodeMediaCheckpoint(requeued)
	if err != nil {
		t.Fatal(err)
	}
	if checkpoint.ManualAttempts != 1 || checkpoint.Attempts == 0 {
		t.Fatalf("checkpoint=%+v", checkpoint)
	}
	// 一分钟内再次手动恢复被拒绝。
	if err := generationrepository.NewStore(store).MarkTaskFailed(task.ID, "", "再次失败"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecoverTaskMedia(generationdto.MediaRecoveryInput{UserID: "u1", TaskID: task.ID}); err == nil {
		t.Fatal("expected manual recovery rate limit")
	}
	// 非本人任务不可恢复。
	if _, err := svc.RecoverTaskMedia(generationdto.MediaRecoveryInput{UserID: "u2", TaskID: task.ID}); err == nil {
		t.Fatal("expected ownership rejection")
	}
}

func TestAdminRecoverTaskMediaRequiresChargeDecisionWhenRefunded(t *testing.T) {
	store := database.OpenTestDB(t)
	prevKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "test-generation-admin-media-secret"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prevKey })
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				return &generationdto.BillingOrderView{ID: orderID, UserID: "u1", TaskID: "task-admin-media", Status: "refunded"}, nil
			},
		},
		Logs: LogDeps{
			LookupLogTask: func(_ *gorm.DB, logID string) (string, string, bool, error) {
				return "task-admin-media", "u1", true, nil
			},
		},
		Admin: AdminDeps{
			AdminCheck: func(actor Actor) error {
				if actor.Role != "admin" {
					return errors.New("forbidden")
				}
				return nil
			},
		},
	})
	expires := time.Now().Add(time.Minute)
	task := &generationdto.Task{
		ID: "task-admin-media", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-1", LeaseExpiresAt: &expires, BillingOrderID: "order-refunded", RouteRun: 1,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	refs := []protocol.MediaReference{{URL: "https://cdn.example/a.png", MIMEType: "image/png"}}
	if err := generationsvc.SaveDeclarativeMediaCheckpoint(store, task, "image", refs); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).MarkTaskFailed(task.ID, "worker-1", "保存失败"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminRecoverTaskMedia(Actor{ID: "admin", Role: "admin"}, "log-1", ""); err == nil {
		t.Fatal("expected refunded billing decision error")
	}
	next, err := svc.AdminRecoverTaskMedia(Actor{ID: "admin", Role: "admin"}, "log-1", generationsvc.RefundedBillingCharge)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := generationsvc.DecodeMediaCheckpoint(next)
	if err != nil || checkpoint.RefundedBilling != generationsvc.RefundedBillingCharge {
		t.Fatalf("checkpoint=%+v err=%v", checkpoint, err)
	}
	if _, err := svc.AdminRecoverTaskMedia(Actor{ID: "u1", Role: "user"}, "log-1", "charge"); err == nil {
		t.Fatal("expected admin permission rejection")
	}
}

func TestTerminalSuccessSettlesAndFailureRefunds(t *testing.T) {
	store := database.OpenTestDB(t)
	type finalizedCall struct {
		orderID string
		outcome billingdto.TaskSettlementOutcome
	}
	finalized := []finalizedCall{}
	failedLogs := 0
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				return &generationdto.BillingOrderView{ID: orderID, UserID: "u1", Capability: "image", Status: "running", BillingMode: "fixed"}, nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				finalized = append(finalized, finalizedCall{orderID: orderID, outcome: outcome})
				return nil
			},
		},
		Logs: LogDeps{
			EnsureFailedAttemptLogged: func(_ *gorm.DB, _ context.Context, _ generationdto.TaskLogSnapshot, _ error) { failedLogs++ },
		},
		Storage: StorageDeps{
			StoreGeneratedResource: func(_ context.Context, _ *gorm.DB, userID, mime string, data []byte, width, height int, durationMs int64) (generationdto.StoredResource, error) {
				return generationdto.StoredResource{
					ID: "res-1", URL: "https://cdn.example/result.png", StorageKey: "resource:res-1",
					Bytes: int64(len(data)), MimeType: mime,
				}, nil
			},
		},
	})
	expires := time.Now().Add(time.Minute)
	okTask := &generationdto.Task{
		ID: "task-ok", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-1", LeaseExpiresAt: &expires, BillingOrderID: "order-ok", ProviderRequestID: "up-ok",
	}
	if err := generationrepository.NewStore(store).CreateTask(okTask); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{"mode": "image", "media": []any{map[string]any{"mediaType": "image", "dataUrl": "data:image/png;base64,AQID"}}}
	if err := svc.succeedUnifiedTask(context.Background(), okTask, "worker-1", result, 100); err != nil {
		t.Fatal(err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask("task-ok")
	if stored.Status != taskstate.TaskStatusSucceeded || !strings.Contains(stored.ResultJSON, "resource:res-1") {
		t.Fatalf("stored=%+v", stored)
	}
	if strings.Contains(stored.ResultJSON, "data:image/png") {
		t.Fatalf("data URL leaked into result: %s", stored.ResultJSON)
	}
	if len(finalized) != 1 || finalized[0].orderID != "order-ok" || finalized[0].outcome.Status != billingdto.TaskOutcomeSucceeded || finalized[0].outcome.Review || finalized[0].outcome.ProviderRequestID != "up-ok" {
		t.Fatalf("finalized=%+v", finalized)
	}

	failTask := &generationdto.Task{
		ID: "task-fail", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-2", LeaseExpiresAt: &expires, BillingOrderID: "order-fail",
	}
	if err := generationrepository.NewStore(store).CreateTask(failTask); err != nil {
		t.Fatal(err)
	}
	if err := svc.failUnifiedTask(context.Background(), failTask, "worker-2", settingssvc.BadRequest("提示词不能为空")); err == nil {
		t.Fatal("expected failure error")
	}
	storedFail, _ := generationrepository.NewStore(store).GetTask("task-fail")
	if storedFail.Status != taskstate.TaskStatusFailed || storedFail.Error != "提示词不能为空" {
		t.Fatalf("failed=%+v", storedFail)
	}
	if len(finalized) != 2 || finalized[1].orderID != "order-fail" || finalized[1].outcome.Status != billingdto.TaskOutcomeFailed || finalized[1].outcome.Review || !finalized[1].outcome.Evidence.UpstreamFailed || failedLogs == 0 {
		t.Fatalf("finalized=%+v logs=%d", finalized, failedLogs)
	}

	cancelTask := &generationdto.Task{
		ID: "task-cancel", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-3", LeaseExpiresAt: &expires, BillingOrderID: "order-cancel",
	}
	if err := generationrepository.NewStore(store).CreateTask(cancelTask); err != nil {
		t.Fatal(err)
	}
	cancelTask.LeaseOwner = "worker-3"
	if err := svc.handleExecutionFailure(store, cancelTask, context.Canceled, false, true); err != nil {
		t.Fatal(err)
	}
	if len(finalized) != 3 || finalized[2].orderID != "order-cancel" || finalized[2].outcome.Status != billingdto.TaskOutcomeCancelled || finalized[2].outcome.Review {
		t.Fatalf("finalized=%+v", finalized)
	}
	storedCancel, _ := generationrepository.NewStore(store).GetTask("task-cancel")
	if storedCancel.Status != taskstate.TaskStatusCancelled {
		t.Fatalf("cancel status=%s", storedCancel.Status)
	}
}

func TestEnqueueUnifiedGenerationTaskPersistsEnvelope(t *testing.T) {
	store := database.OpenTestDB(t)
	wakes := 0
	svc := New(store, Deps{
		Storage: StorageDeps{
			AdmitMediaTaskCreate: func(_ *gorm.DB, userID string, bytes int64) error {
				if userID != "u1" || bytes <= 0 {
					t.Fatalf("admit called with user=%s bytes=%d", userID, bytes)
				}
				return nil
			},
		},
		Runtime: RuntimeDeps{
			Wake: func() { wakes++ },
		},
	})
	task, err := svc.enqueueUnifiedGenerationTask(enqueueTaskInput{
		Ctx:      context.Background(),
		Actor:    Actor{ID: "u1"},
		Req:      generationsvc.CreateTaskRequest{Type: "canvas_image", Prompt: "hello", SourceID: "p1", NodeID: "n1", ClientTaskID: "client-task-1"},
		TaskType: "canvas_image", Mode: "image", ModelKey: "demo", OrderID: "",
		Channel: channelsdto.ChannelRuntime{ID: "c1", Name: "系统渠道"},
		Row:     ChannelModel{ID: "row-1", ChannelID: "c1", ModelKey: "demo", Capability: "image", Protocol: "runninghub-workflow-image", Enabled: true},
		Input: map[string]any{
			"mode": "image", "prompt": "hello",
			"config": map[string]any{"channelId": "c1", "model": "demo"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(task.ID, "task_") || task.ClientTaskID != "client-task-1" || task.ExecutionKind != generationdto.ExecutionKindStandard || task.Status != taskstate.TaskStatusQueued || wakes != 1 {
		t.Fatalf("task=%+v wakes=%d", task, wakes)
	}
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	if exec.Custom || exec.Mode != "image" || exec.ModelKey != "demo" || exec.ChannelID != "c1" || exec.ChannelName != "系统渠道" || exec.Source != "canvas" || exec.NodeID != "n1" {
		t.Fatalf("exec=%+v", exec)
	}
	summary := svc.TaskSummaryForOutput(task)
	if summary.Source != "canvas" || summary.SourceID != "p1" || summary.ClientContext == nil || summary.ClientContext.NodeID != "n1" {
		t.Fatalf("summary=%+v", summary)
	}
}

func TestValidateTaskCapabilityRejectsMismatch(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := New(store, Deps{
		Channels: ChannelDeps{
			GetChannelModel: func(_ *gorm.DB, channelID, modelKey string) (ChannelModel, bool, error) {
				return ChannelModel{
					ID: "row-1", ChannelID: channelID, ModelKey: modelKey, Capability: "image",
					Protocol: "openai-image", Enabled: true, CapabilityConfigJSON: `{"version":1}`,
				}, true, nil
			},
			ResolveStoredChannelModelCapability: func(row ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{}, nil
			},
		},
	})
	err := svc.ValidateTaskCapability(store, map[string]any{
		"mode":   "video",
		"config": map[string]any{"channelId": "c1", "model": "m1"},
	})
	if err == nil {
		t.Fatal("expected capability mismatch error")
	}
	if err := svc.ValidateTaskCapability(store, nil); err == nil {
		t.Fatal("expected empty input error")
	}
}

func TestProtocolExecutorRequestAndLog(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
	store := database.OpenTestDB(t)
	var logged []generationdto.TaskLogEntry
	svc := New(store, Deps{
		Logs: LogDeps{
			LogUpstreamCall: func(ctx context.Context, entry generationdto.TaskLogEntry) {
				logged = append(logged, entry)
			},
		},
		Runtime: RuntimeDeps{
			Pool: outbound.NewPool(),
		},
	})
	server := newJSONTestServer(t)
	defer server.Close()

	cfg := generationsvc.ProtocolTransportConfig{BaseURL: server.URL, APIKey: "sk-test"}
	spec := protocol.RequestSpec{
		Method: "POST", Path: "/v1/images", ContentType: "application/json",
		Body: map[string]any{"model": "demo", "prompt": "cat"},
	}
	data, err := svc.executeProtocolRequest(store, context.Background(), cfg, spec)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"ok":true`) {
		t.Fatalf("response=%s", data)
	}
	if len(logged) != 1 {
		t.Fatalf("logs=%d", len(logged))
	}
	entry := logged[0]
	if entry.Source != "backend-task" || entry.Method != "POST" || entry.StatusCode != 200 || entry.Billable != true || entry.Path != "/v1/images" {
		t.Fatalf("entry=%+v", entry)
	}
	if !strings.Contains(entry.RequestBody, "cat") {
		t.Fatalf("requestBody=%s", entry.RequestBody)
	}

	// 上游失败时日志记录状态码与错误。
	specFail := protocol.RequestSpec{Method: "GET", Path: "/v1/fail", ContentType: ""}
	if _, err := svc.executeProtocolRequest(store, context.Background(), cfg, specFail); err == nil {
		t.Fatal("expected upstream HTTP error")
	}
	if len(logged) != 2 || logged[1].StatusCode != 500 || logged[1].Error == "" {
		t.Fatalf("failure log=%+v", logged)
	}
}

func TestProtocolRequestBodyFormAndMultipart(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := New(store, Deps{})
	spec := protocol.RequestSpec{ContentType: "application/x-www-form-urlencoded", Body: map[string]any{"a": "1", "b": []any{"x", "y"}}}
	reader, contentType, err := svc.protocolRequestBody(store, context.Background(), generationsvc.ProtocolTransportConfig{}, spec)
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		t.Fatalf("contentType=%s err=%v", contentType, err)
	}
	buf, _ := io.ReadAll(reader)
	if !strings.Contains(string(buf), "a=1") || !strings.Contains(string(buf), "b=x") {
		t.Fatalf("form body=%s", buf)
	}

	multipartSpec := protocol.RequestSpec{
		ContentType: "multipart/form-data",
		Body:        map[string]any{"prompt": "cat"},
		Files: []protocol.RequestFilePart{{
			Name: "image", Filename: "a.png", MIMEType: "image/png",
			Reference: protocol.MediaReference{DataURL: "data:image/png;base64,AQID"},
		}},
	}
	reader, contentType, err = svc.protocolRequestBody(store, context.Background(), generationsvc.ProtocolTransportConfig{}, multipartSpec)
	if err != nil || !strings.HasPrefix(contentType, "multipart/form-data;") {
		t.Fatalf("contentType=%s err=%v", contentType, err)
	}
	body, _ := io.ReadAll(reader)
	if !strings.Contains(string(body), "name=\"image\"") || !strings.Contains(string(body), "prompt") {
		t.Fatalf("multipart body invalid: %s", body)
	}
}

func TestDeferProviderPollAndUnsupportedTaskTypeFail(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				return nil, nil
			},
		},
		Runtime: RuntimeDeps{
			Wake: func() {},
		},
	})
	expires := time.Now().Add(time.Minute)
	task := &generationdto.Task{
		ID: "task-poll", UserID: "u1", Type: "canvas_video", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-1", LeaseExpiresAt: &expires, Progress: 5, RouteRun: 1,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := svc.deferUnifiedProviderPoll(task, "worker-1", generationsvc.DeclarativeSubmitHold{
		UpstreamTaskID: "up-1", Stage: "后台仍在生成", PollDelay: time.Minute, Hold: true,
	}); err != nil {
		t.Fatal(err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored.ProviderRequestID != "up-1" || stored.PollStage != "poll" || stored.NextPollAt == nil || stored.Stage != "后台仍在生成" || stored.Progress < 10 {
		t.Fatalf("stored=%+v", stored)
	}
	bad := &generationdto.Task{
		ID: "task-bad", UserID: "u1", Type: "unknown", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-2", LeaseExpiresAt: &expires,
	}
	if err := generationrepository.NewStore(store).CreateTask(bad); err != nil {
		t.Fatal(err)
	}
	if err := svc.processCanvasGenerationTask(context.Background(), bad, "worker-2"); err == nil {
		t.Fatal("expected unsupported task type error")
	}
	storedBad, _ := generationrepository.NewStore(store).GetTask(bad.ID)
	if storedBad.Status != taskstate.TaskStatusFailed {
		t.Fatalf("bad status=%s", storedBad.Status)
	}
}

func TestTaskSummaryJSONKeepsPublicShape(t *testing.T) {
	task := &generationdto.Task{
		ID: "t-json", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded, TextDraft: "hi",
		InputJSON: `{"source":"canvas"}`, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	summary := taskSummaryForOutput(*task, nil)
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"resultState":"READY"`) || !strings.Contains(string(raw), `"text":"hi"`) {
		t.Fatalf("summary json=%s", raw)
	}
}

func newJSONTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/fail":
			http.Error(w, "upstream boom", http.StatusInternalServerError)
		default:
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") != "Bearer sk-test" {
				http.Error(w, "missing auth", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"echo":` + string(body) + `}`))
		}
	}))
}
