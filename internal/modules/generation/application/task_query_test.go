package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

type queryFakeAdapter struct {
	baseURL string
	poll    string
	status  protocol.Status
}

func (a queryFakeAdapter) Metadata() protocol.Metadata {
	poll := a.poll
	if poll == "" && a.status == "" {
		poll = "/poll"
	}
	return protocol.Metadata{
		ID: "fake-image", Version: "1.0.0", Name: "Fake", Enabled: true, Execution: "declarative",
		Categories: []protocol.Capability{protocol.CapabilityImage},
		Scopes:     []protocol.Surface{protocol.SurfaceAdminSystemChannel, protocol.SurfaceCanvas},
		Create:     "/create", Poll: poll, DetachedPolling: true,
	}
}

func (a queryFakeAdapter) BuildCreate(_ context.Context, req protocol.RequestContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{Method: "POST", Path: "/create", ContentType: "application/json", Body: map[string]any{"prompt": req.Request.Prompt}}, nil
}

func (a queryFakeAdapter) ParseCreate(_ context.Context, _ []byte) (protocol.CreateResult, error) {
	return protocol.CreateResult{TaskID: "up-1", Status: protocol.StatusPending}, nil
}

func (a queryFakeAdapter) BuildPoll(_ context.Context, poll protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{Method: "GET", Path: "/poll/" + poll.TaskID}, nil
}

func (a queryFakeAdapter) BuildCancel(_ context.Context, _ protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{Method: "POST", Path: "/cancel"}, nil
}

func (a queryFakeAdapter) ParsePoll(_ context.Context, poll protocol.PollContext, _ []byte) (protocol.PollResult, error) {
	status := a.status
	if status == "" {
		status = protocol.StatusSucceeded
	}
	result := protocol.PollResult{TaskID: poll.TaskID, Status: status}
	if status == protocol.StatusSucceeded {
		result.Result = &protocol.Result{
			Images: []protocol.MediaReference{{URL: a.baseURL + "/file.png", MIMEType: "image/png"}},
			Usage:  map[string]any{"total_tokens": float64(12)},
		}
	}
	if status == protocol.StatusFailed {
		result.Message = "upstream failed"
	}
	return result, nil
}

func TestQueryBillingTaskDoesNotMutateOrDownload(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })

	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if strings.Contains(r.URL.Path, "/file") {
			t.Errorf("readonly query downloaded media: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"done":true}`))
	}))
	defer server.Close()

	store, svc, task, order := seedStandardQueryFixture(t, server.URL, "up-real-1", taskstate.TaskStatusRunning, "")
	beforeTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	beforeOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)

	got, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{
		TaskID: task.ID, UserID: task.UserID, ExecutionKind: generationdto.ExecutionKindStandard, ProviderRequestID: "up-real-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != generationsvc.TaskQueryTerminal || got.Status != string(taskstate.TaskStatusSucceeded) || got.ProviderRequestID != "up-real-1" {
		t.Fatalf("query=%+v", got)
	}
	if !got.Evidence.UpstreamSucceeded || got.Evidence.Delivered {
		t.Fatalf("evidence=%+v", got.Evidence)
	}
	afterTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	afterOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if afterTask.Status != beforeTask.Status || afterTask.UpdatedAt != beforeTask.UpdatedAt || afterTask.SettlementEvidenceJSON != beforeTask.SettlementEvidenceJSON {
		t.Fatalf("query mutated task before=%+v after=%+v", beforeTask, afterTask)
	}
	if afterOrder.Status != beforeOrder.Status || afterOrder.UpdatedAt != beforeOrder.UpdatedAt {
		t.Fatalf("query mutated order before=%+v after=%+v", beforeOrder, afterOrder)
	}
	for _, req := range requests {
		if strings.Contains(req, "/file") {
			t.Fatalf("requests=%v", requests)
		}
	}
}

func TestQueryBillingTaskRejectsTaskIDAndUnsupportedPoll(t *testing.T) {
	store := testdb.OpenTestDB(t)
	task := generationdto.Task{
		ID: "task-query-id", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindStandard, ProviderRequestID: "task-query-id",
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{})
	got, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{TaskID: task.ID, UserID: "u1", ProviderRequestID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != generationsvc.TaskQueryPending {
		t.Fatalf("task id must not be treated as upstream id: %+v", got)
	}

	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	store, svc, task, _ = seedStandardQueryFixture(t, server.URL, "up-nopoll", taskstate.TaskStatusRunning, "nopoll")
	got, err = svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{TaskID: task.ID, UserID: "u1", ProviderRequestID: "up-nopoll"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != generationsvc.TaskQueryUnsupported {
		t.Fatalf("missing poll must be unsupported: %+v", got)
	}
}

func TestQueryBillingTaskUnauthorizedAndFailedStayUnknown(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"no"}`))
	}))
	defer server.Close()
	_, svc, task, _ := seedStandardQueryFixture(t, server.URL, "up-auth", taskstate.TaskStatusRunning, "")
	got, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{TaskID: task.ID, UserID: "u1", ProviderRequestID: "up-auth"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != generationsvc.TaskQueryUnauthorized {
		t.Fatalf("unauthorized=%+v", got)
	}

	mismatch, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{TaskID: task.ID, UserID: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if mismatch.Kind != generationsvc.TaskQueryUnauthorized {
		t.Fatalf("mismatch=%+v", mismatch)
	}
}

func TestReconcileQueryKeepsReviewVersionAndMissingEvidenceUncertain(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"pending":true}`))
	}))
	defer server.Close()

	store, svc, task, order := seedStandardQueryFixture(t, server.URL, "up-pending", taskstate.TaskStatusRunning, "pending")
	version := queryReviewVersion(t, store, order.ID)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	querier := generationBillingQuerier{svc: svc}
	result, err := billingsvc.ReconcileBillingOrderWithQuerier(context.Background(), store, admin, order.ID, billingsvc.AdminReconcileBillingRequest{
		ReviewVersion: version, Note: "查单未决",
	}, querier, testBillingTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if result.QueryKind != billingsvc.TaskQueryPending || result.Outcome != "processing" {
		t.Fatalf("pending reconcile=%+v", result)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusRunning {
		t.Fatalf("pending query changed order: %+v", stored)
	}

	failed := generationdto.Task{
		ID: "task-missing-ev", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusFailed,
		ExecutionKind: generationdto.ExecutionKindStandard, BillingOrderID: "",
	}
	if err := generationrepository.NewStore(store).CreateTask(&failed); err != nil {
		t.Fatal(err)
	}
	failOrder := seedQueryBillingOrder(t, store, "u1", failed.ID, "k-missing-ev", 800)
	if err := store.Exec("UPDATE tasks SET billing_order_id = ? WHERE id = ?", failOrder.ID, failed.ID).Error; err != nil {
		t.Fatal(err)
	}
	missing, err := billingsvc.ReconcileBillingOrderWithQuerier(context.Background(), store, admin, failOrder.ID, billingsvc.AdminReconcileBillingRequest{
		ReviewVersion: queryReviewVersion(t, store, failOrder.ID), Note: "失败但无证据",
	}, querier, testBillingTaskSnapshots())
	if err != nil {
		t.Fatal(err)
	}
	if missing.Status != billingdto.BillingStatusUncertain {
		t.Fatalf("missing evidence must not refund: %+v", missing)
	}
	account, _ := billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if account.AvailableMicrocredits != 0 {
		t.Fatalf("missing evidence refunded: %+v", account)
	}
	_ = task
}

type generationBillingQuerier struct{ svc Service }

func (q generationBillingQuerier) QueryTask(ctx context.Context, req billingsvc.TaskExecutorQueryRequest) (billingsvc.TaskExecutorQueryResult, error) {
	got, err := q.svc.QueryBillingTask(ctx, generationsvc.TaskQueryRequest{
		TaskID: req.TaskID, UserID: req.UserID, ExecutionKind: req.ExecutionKind,
		ProviderRequestID: req.ProviderRequestID, BillingOrderID: req.BillingOrderID,
	})
	if err != nil {
		return billingsvc.TaskExecutorQueryResult{}, err
	}
	return billingsvc.TaskExecutorQueryResult{
		Kind: got.Kind, Status: got.Status, ProviderRequestID: got.ProviderRequestID, Message: got.Message,
		Evidence: billingdto.DecodeSettlementEvidence(generationsvc.EncodeTaskQueryEvidence(got.Evidence)),
	}, nil
}

func seedStandardQueryFixture(t *testing.T, baseURL, providerID string, status taskstate.TaskStatus, mode string) (*gorm.DB, Service, generationdto.Task, *billingdto.BillingOrder) {
	t.Helper()
	store := testdb.OpenTestDB(t)
	adapter := queryFakeAdapter{baseURL: baseURL}
	switch mode {
	case "nopoll":
		adapter.poll = " "
		adapter.status = protocol.StatusSucceeded
	case "pending":
		adapter.poll = "/poll"
		adapter.status = protocol.StatusPending
	default:
		adapter.poll = "/poll"
		adapter.status = protocol.StatusSucceeded
	}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	const releaseDigest = "sha256-query-fixture-digest"
	if err := registry.RegisterRelease("fake-image-plugin", "1.0.0", releaseDigest, true, true, []protocol.Adapter{adapter}, nil); err != nil {
		t.Fatal(err)
	}
	channel := channelsdto.ChannelRuntime{ID: "ch-1", Name: "系统渠道", BaseURL: baseURL, APIKey: "k", Enabled: true}
	connRef, err := protocolConnectionRef(&channel)
	if err != nil {
		t.Fatal(err)
	}
	const capJSON = `{"version":1,"image":{"maxOutputs":1}}`
	bindingRaw, err := json.Marshal(generationsvc.TaskProtocolBinding{
		PluginID: "fake-image-plugin", Version: "1.0.0", Digest: releaseDigest, ProviderID: "fake-image",
		ChannelID: channel.ID, ChannelModelID: "cm-1", ConnectionRef: connRef,
		UpstreamModel: "demo", ProfileModel: "demo", Capability: "image", CapabilityConfig: capJSON,
	})
	if err != nil {
		t.Fatal(err)
	}
	inputJSON, err := generationsvc.WithTaskExecEnvelope(map[string]any{
		"mode": "image", "prompt": "cat",
		"config": map[string]any{"channelId": channel.ID, "interfaceType": "fake-image", "model": "demo"},
	}, generationsvc.TaskExecEnvelope{ChannelID: channel.ID, ChannelModelID: "cm-1", ModelKey: "demo", Protocol: "fake-image", Mode: "image", Capability: "image"})
	if err != nil {
		t.Fatal(err)
	}
	task := generationdto.Task{
		ID: "task-query-" + providerID, UserID: "u1", Type: "canvas_image", Status: status,
		ExecutionKind: generationdto.ExecutionKindStandard, ProviderRequestID: providerID,
		InputJSON: inputJSON, ProtocolBindingJSON: string(bindingRaw), Model: "demo",
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	order := seedQueryBillingOrder(t, store, "u1", task.ID, "k-"+providerID, 1000)
	if err := store.Exec("UPDATE tasks SET billing_order_id = ? WHERE id = ?", order.ID, task.ID).Error; err != nil {
		t.Fatal(err)
	}
	task.BillingOrderID = order.ID
	svc := New(store, Deps{
		Channels: ChannelDeps{
			GetModelChannel: func(*gorm.DB, string) (channelsdto.ChannelRuntime, bool, error) {
				return channel, true, nil
			},
			AcquireModelChannel: func(context.Context, *gorm.DB, string, channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				return channel, true, nil
			},
			GetChannelModel: func(*gorm.DB, string, string) (ChannelModel, bool, error) {
				return ChannelModel{ID: "cm-1", ChannelID: channel.ID, ModelKey: "demo", Protocol: "fake-image", Capability: "image", Enabled: true, CapabilityConfigJSON: capJSON}, true, nil
			},
			ResolveStoredChannelModelCapability: func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{Image: &channelsvc.ImageCapabilityConfig{MaxOutputs: 1}}, nil
			},
		},
		Runtime: RuntimeDeps{
			Pool:             outbound.NewPool(),
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
		Billing: BillingDeps{
			ParseTokenUsage: func([]byte, string) (billingdto.TokenUsage, error) {
				return billingdto.TokenUsage{InputTokens: 12, Available: true}, nil
			},
		},
	})
	return store, svc, task, order
}

func seedQueryBillingOrder(t *testing.T, store *gorm.DB, userID, taskID, key string, credits int64) *billingdto.BillingOrder {
	t.Helper()
	if _, err := billingrepository.NewStore(store).AddPoolAvailable(userID, billingdto.CreditPoolGeneral, credits); err != nil {
		t.Fatal(err)
	}
	order := billingdto.BillingOrder{
		UserID: userID, TaskID: taskID, IdempotencyKey: key, RequestHash: key,
		ReservedAmountMicrocredits: credits, Status: billingdto.BillingStatusReserved,
		BillingAccountID: billingdto.PersonalAccountID(userID), MultiplierBasisPoints: 10_000, ModelKey: "demo",
		BillingMode: billingdto.BillingModeFixedRequest,
	}
	saved, err := billingrepository.NewStore(store).ReserveBillingOrder(&order)
	if err != nil {
		t.Fatal(err)
	}
	if err := billingsvc.MarkBillingRunning(store, saved.ID, ""); err != nil {
		t.Fatal(err)
	}
	stored, err := billingrepository.NewStore(store).GetBillingOrder(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func queryReviewVersion(t *testing.T, store *gorm.DB, orderID string) string {
	t.Helper()
	listed, err := billingsvc.ListAdminBillingOrders(store, generationsvc.FailedTaskIDs, testBillingTaskSnapshots(), "running", orderID, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range listed.Orders {
		if item.ID == orderID {
			return item.ReviewVersion
		}
	}
	t.Fatalf("missing review version for %s at %s", orderID, time.Now().UTC())
	return ""
}
