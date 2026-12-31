package application

import (
	"context"
	"encoding/json"
	"errors"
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
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func setupProviderCancellationFixture(t *testing.T, pollStatus string) (Service, *gorm.DB, *generationdto.Task, *[]string, *[]billingdto.TaskSettlementOutcome) {
	t.Helper()
	store := openTestStore(t)
	setTestPrivateUpstreams(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"id": "up-cancel-1", "status": pollStatus},
		})
	}))
	t.Cleanup(server.Close)

	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-cancel-proto","version":"1.0.0","name":"TestCancel","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-cancel-proto","label":"Test","capabilities":["image"],"scopes":["canvas"],
			"create":{"method":"POST","path":"/gen"},
			"poll":{"method":"GET","path":"/v1/tasks/{{taskId}}"},
			"cancel":{"method":"POST","path":"/v1/tasks/{{taskId}}/cancel"},
			"response":{"taskIdPaths":["data.id"],"statusPaths":["data.status"],"resultKind":"image"}}]}
	}`)
	adapter, err := protocol.LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	const releaseDigest = "sha256-cancel-fixture-digest"
	if err := registry.RegisterRelease("test-cancel-proto", "1.0.0", releaseDigest, true, true, []protocol.Adapter{adapter}, nil); err != nil {
		t.Fatal(err)
	}
	channel := channelsdto.ChannelRuntime{
		ID: "ch-cancel-1", Name: "CancelChannel", BaseURL: server.URL, APIKey: "k-cancel",
		Enabled: true, Timeout: 30,
	}
	connRef, err := protocolConnectionRef(&channel)
	if err != nil {
		t.Fatal(err)
	}
	const capJSON = `{"version":1,"image":{"maxOutputs":1}}`
	bindingRaw, err := json.Marshal(generationsvc.TaskProtocolBinding{
		PluginID: "test-cancel-proto", Version: "1.0.0", Digest: releaseDigest, ProviderID: "test-cancel-proto",
		ChannelID: channel.ID, ChannelModelID: "cm-cancel-1", ConnectionRef: connRef,
		UpstreamModel: "img-1", ProfileModel: "img-1", Capability: "image", CapabilityConfig: capJSON,
	})
	if err != nil {
		t.Fatal(err)
	}
	inputJSON, err := generationsvc.WithTaskExecEnvelope(map[string]any{
		"mode":   "image",
		"prompt": "cancel me",
		"config": map[string]any{"channelId": channel.ID, "interfaceType": "test-cancel-proto", "model": "img-1"},
	}, generationsvc.TaskExecEnvelope{
		ChannelID: channel.ID, ChannelModelID: "cm-cancel-1", ModelKey: "img-1",
		Protocol: "test-cancel-proto", Mode: "image", Capability: "image",
	})
	if err != nil {
		t.Fatal(err)
	}

	events := &[]string{}
	outcomes := &[]billingdto.TaskSettlementOutcome{}
	svc := testService(t, store)
	svc.deps.Channels.GetModelChannel = func(_ *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
		if id != channel.ID {
			return channelsdto.ChannelRuntime{}, false, nil
		}
		return channel, true, nil
	}
	svc.deps.Channels.AcquireModelChannel = func(_ context.Context, _ *gorm.DB, id string, _ channelsvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
		if id != channel.ID {
			return channelsdto.ChannelRuntime{}, false, nil
		}
		return channel, true, nil
	}
	svc.deps.Channels.GetChannelModel = func(_ *gorm.DB, channelID, modelKey string) (ChannelModel, bool, error) {
		return ChannelModel{
			ID: "cm-cancel-1", ChannelID: channelID, ModelKey: modelKey, Protocol: "test-cancel-proto",
			Capability: "image", Enabled: true, CapabilityConfigJSON: capJSON,
		}, true, nil
	}
	svc.deps.Channels.GetChannelModelByID = func(_ *gorm.DB, id string) (ChannelModel, bool, error) {
		return ChannelModel{
			ID: id, ChannelID: channel.ID, ModelKey: "img-1", Protocol: "test-cancel-proto",
			Capability: "image", Enabled: true, CapabilityConfigJSON: capJSON,
		}, true, nil
	}
	svc.deps.Channels.ResolveStoredChannelModelCapability = func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
		return &channelsvc.ModelCapabilityConfig{Image: &channelsvc.ImageCapabilityConfig{MaxOutputs: 1}}, nil
	}
	svc.deps.Runtime.ProtocolRegistry = func() (*protocol.Registry, error) {
		return registry, nil
	}
	svc.deps.Billing.LockTaskSettlementAccountTx = func(_ *gorm.DB, orderID string) error {
		if orderID != "" {
			*events = append(*events, "lock_account")
		}
		return nil
	}
	svc.deps.Billing.FinalizeTaskOutcomeInTx = func(_ *gorm.DB, _ string, outcome billingdto.TaskSettlementOutcome) error {
		*events = append(*events, "finalize_outcome")
		*outcomes = append(*outcomes, outcome)
		return nil
	}

	cbName := "test_provider_cancel_lock_order_" + pollStatus
	if err := store.Callback().Update().Before("gorm:update").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement != nil && strings.Contains(tx.Statement.Table, "tasks") {
			*events = append(*events, "tasks_write")
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Callback().Update().Remove(cbName) })

	now := time.Now()
	past := now.Add(-time.Second)
	task := &generationdto.Task{
		ID:                  "task-cancel-" + pollStatus,
		UserID:              "u-cancel",
		Type:                "canvas_image",
		Status:              taskstate.TaskStatusCancelled,
		Model:               "img-1",
		ProviderRequestID:   "up-cancel-1",
		BillingOrderID:      "order-cancel-" + pollStatus,
		InputJSON:           inputJSON,
		ProtocolBindingJSON: string(bindingRaw),
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).ClaimTaskProviderCancellation(task.UserID, task.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).UpdateTaskProviderCancellation(task.ID, "", taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusRequested, "", &past, nil); err != nil {
		t.Fatal(err)
	}
	claimed, err := generationrepository.NewStore(store).ClaimNextTaskProviderCancellation("provider-cancel:worker-1", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("ClaimNextTaskProviderCancellation claimed=%v err=%v", claimed, err)
	}
	*events = (*events)[:0]
	return svc, store, claimed, events, outcomes
}

func assertCancelLockOrder(t *testing.T, name string, events []string) {
	t.Helper()
	lockIdx, taskIdx, finalizeIdx := -1, -1, -1
	for i, ev := range events {
		switch ev {
		case "lock_account":
			if lockIdx == -1 {
				lockIdx = i
			}
		case "tasks_write":
			if taskIdx == -1 {
				taskIdx = i
			}
		case "finalize_outcome":
			if finalizeIdx == -1 {
				finalizeIdx = i
			}
		}
	}
	if lockIdx == -1 || taskIdx == -1 || finalizeIdx == -1 || !(lockIdx < taskIdx && taskIdx < finalizeIdx) {
		t.Fatalf("%s violated global lock order (want lock_account < tasks_write < finalize_outcome), got %v", name, events)
	}
}

// HIGH-09：验证 provider_cancellation 全部 4 条结算路径（confirmed / succeeded / failed / uncertain）
// 均严格遵守全局锁序：先调 LockTaskSettlementAccountTx 预锁算力账户，再以 lease_owner fencing 写 tasks，最后 Finalize。
func TestProviderCancellationReconcileLockOrder(t *testing.T) {
	t.Run("confirmed", func(t *testing.T) {
		svc, store, claimed, events, outcomes := setupProviderCancellationFixture(t, "cancelled")
		if err := svc.reconcileProviderCancellation(context.Background(), claimed); err != nil {
			t.Fatalf("reconcile confirmed: %v", err)
		}
		assertCancelLockOrder(t, "confirmed", *events)
		if len(*outcomes) != 1 || (*outcomes)[0].Review {
			t.Fatalf("outcomes = %+v", *outcomes)
		}
		stored, _ := generationrepository.NewStore(store).GetTask(claimed.ID)
		if stored == nil || stored.ProviderCancelStatus != taskstate.ProviderCancelStatusConfirmed || stored.LeaseOwner != "" {
			t.Fatalf("stored = %+v", stored)
		}
	})

	t.Run("succeeded", func(t *testing.T) {
		svc, store, claimed, events, outcomes := setupProviderCancellationFixture(t, "completed")
		if err := svc.reconcileProviderCancellation(context.Background(), claimed); err != nil {
			t.Fatalf("reconcile succeeded: %v", err)
		}
		assertCancelLockOrder(t, "succeeded", *events)
		if len(*outcomes) != 1 || !(*outcomes)[0].Review || !(*outcomes)[0].Evidence.UpstreamSucceeded {
			t.Fatalf("outcomes = %+v", *outcomes)
		}
		stored, _ := generationrepository.NewStore(store).GetTask(claimed.ID)
		if stored == nil || stored.ProviderCancelStatus != taskstate.ProviderCancelStatusUncertain || !strings.Contains(stored.SettlementEvidenceJSON, `"upstreamSucceeded":true`) {
			t.Fatalf("stored = %+v", stored)
		}
	})

	t.Run("failed", func(t *testing.T) {
		svc, _, claimed, events, outcomes := setupProviderCancellationFixture(t, "failed")
		if err := svc.reconcileProviderCancellation(context.Background(), claimed); err != nil {
			t.Fatalf("reconcile failed: %v", err)
		}
		assertCancelLockOrder(t, "failed", *events)
		if len(*outcomes) != 1 || (*outcomes)[0].Review || !(*outcomes)[0].Evidence.UpstreamFailed {
			t.Fatalf("outcomes = %+v", *outcomes)
		}
	})

	t.Run("markProviderCancellationUncertain", func(t *testing.T) {
		svc, store, claimed, events, outcomes := setupProviderCancellationFixture(t, "processing")
		if err := svc.markProviderCancellationUncertain(store, claimed, "超过最大重试次数"); err != nil {
			t.Fatalf("markProviderCancellationUncertain: %v", err)
		}
		assertCancelLockOrder(t, "markProviderCancellationUncertain", *events)
		if len(*outcomes) != 1 || !(*outcomes)[0].Review {
			t.Fatalf("outcomes = %+v", *outcomes)
		}
	})
}

// HIGH-09：验证 lease_owner fencing——当取消对账任务已被新 worker 接管后，
// 失租旧代次执行 reconcileProviderCancellation 或 markProviderCancellationUncertain 必须被冲突拦截，
// 不得覆盖新 worker 的租约、不得写证据、不得调用 FinalizeTaskOutcomeInTx。
func TestProviderCancellationLeaseOwnerFencingRejectsStaleWorker(t *testing.T) {
	svc, store, staleTask, _, outcomes := setupProviderCancellationFixture(t, "cancelled")

	// 模拟租约到期后被新 worker-2 接管。
	newExpiry := time.Now().Add(time.Minute)
	if err := store.Table("tasks").Where("id = ?", staleTask.ID).Updates(map[string]any{
		"lease_owner":      "provider-cancel:worker-2",
		"lease_expires_at": &newExpiry,
	}).Error; err != nil {
		t.Fatal(err)
	}

	err := svc.reconcileProviderCancellation(context.Background(), staleTask)
	if !errors.Is(err, generationrepository.ErrTaskProviderCancellationConflict) {
		t.Fatalf("stale worker reconcile err = %v, want ErrTaskProviderCancellationConflict", err)
	}
	if len(*outcomes) != 0 {
		t.Fatalf("stale worker must NOT finalize billing, got %+v", *outcomes)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(staleTask.ID)
	if stored == nil || stored.LeaseOwner != "provider-cancel:worker-2" || stored.ProviderCancelStatus != taskstate.ProviderCancelStatusRequested {
		t.Fatalf("stale worker corrupted task leased by worker-2: %+v", stored)
	}

	// 旧代次直接调 markProviderCancellationUncertain 同样必须被 lease_owner fencing 拒绝。
	if err := svc.markProviderCancellationUncertain(store, staleTask, "旧代次误写"); !errors.Is(err, generationrepository.ErrTaskProviderCancellationConflict) {
		t.Fatalf("stale markProviderCancellationUncertain err = %v, want conflict", err)
	}
	if len(*outcomes) != 0 {
		t.Fatalf("stale uncertain call must NOT finalize billing, got %+v", *outcomes)
	}
	stored, _ = generationrepository.NewStore(store).GetTask(staleTask.ID)
	if stored == nil || stored.LeaseOwner != "provider-cancel:worker-2" || stored.ProviderCancelStatus != taskstate.ProviderCancelStatusRequested {
		t.Fatalf("stale uncertain call corrupted task: %+v", stored)
	}
}
