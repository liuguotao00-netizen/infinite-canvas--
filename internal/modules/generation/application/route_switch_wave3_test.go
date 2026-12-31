package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

const wave3ProtocolDigest = "sha256-wave3-test-digest"

func wave3ProtocolRegistry(t *testing.T) *protocol.Registry {
	t.Helper()
	registry, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	imgAdapter := &declarativeProtocolStub{
		meta: protocol.Metadata{ID: "openai-image", Version: "1.0.0", Enabled: true, Execution: "declarative", Categories: []protocol.Capability{protocol.CapabilityImage}},
	}
	vidAdapter := &declarativeProtocolStub{
		meta: protocol.Metadata{ID: "openai-video", Version: "1.0.0", Enabled: true, Execution: "declarative", Categories: []protocol.Capability{protocol.CapabilityVideo}},
	}
	if err := registry.Register(imgAdapter); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(vidAdapter); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterRelease("wave3-img", "1.0.0", wave3ProtocolDigest, true, true, []protocol.Adapter{imgAdapter}, nil); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterRelease("wave3-vid", "1.0.0", wave3ProtocolDigest, true, true, []protocol.Adapter{vidAdapter}, nil); err != nil {
		t.Fatal(err)
	}
	return registry
}

func wave3CandidateChannelDeps(candidates []*channelsvc.RoutedModel) (func(*gorm.DB, string) (channelsdto.ChannelRuntime, bool, error), func(*gorm.DB, string, string) (ChannelModel, bool, error)) {
	byKey := map[string]ChannelModel{}
	channels := map[string]channelsdto.ChannelRuntime{}
	for _, c := range candidates {
		cm := ChannelModelFromChannelsDTO(c.ChannelModel)
		byKey[cm.ChannelID+"\x00"+cm.ModelKey] = cm
		channels[cm.ChannelID] = channelsdto.ChannelRuntime{
			ID: cm.ChannelID, Name: cm.ChannelLabel, BaseURL: "https://api.example.com", APIKey: "k-" + cm.ChannelID, Enabled: true,
		}
	}
	getCh := func(_ *gorm.DB, id string) (channelsdto.ChannelRuntime, bool, error) {
		ch, ok := channels[id]
		return ch, ok, nil
	}
	getModel := func(_ *gorm.DB, cid, mk string) (ChannelModel, bool, error) {
		row, ok := byKey[cid+"\x00"+mk]
		return row, ok, nil
	}
	return getCh, getModel
}

func wave3CandidateResolvedInput(c *channelsvc.RoutedModel, mode string, extra map[string]any) map[string]any {
	cfg := map[string]any{
		"channelId":        c.ChannelModel.ChannelID,
		"model":            c.ChannelModel.ModelKey,
		"providerModelKey": c.ChannelModel.ModelKey,
		"interfaceType":    c.ChannelModel.Protocol,
		"protocolRelease":  c.ChannelModel.ProtocolRelease,
		"priceRevision":    c.ChannelModel.PriceVersion,
		"profileRevision":  c.ChannelModel.CapabilityVersion,
	}
	if c.PriceTier != nil {
		cfg["priceTierId"] = c.PriceTier.ID
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return map[string]any{"mode": mode, "config": cfg}
}

func seedWave3RouteSwitchTask(t *testing.T, store *gorm.DB, task *generationmodel.Task) {
	t.Helper()
	now := time.Now()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	if task.UpdatedAt.IsZero() {
		task.UpdatedAt = now
	}
	if task.ExecutionKind == "" {
		task.ExecutionKind = generationdto.ExecutionKindStandard
	}
	if task.IdempotencyKey == "" {
		task.IdempotencyKey = "idem-" + task.ID
	}
	if task.RequestHash == "" {
		task.RequestHash = "hash-" + task.ID
	}
	if task.ProviderSubmitKey == "" {
		task.ProviderSubmitKey = "submit-" + task.ID
	}
	if task.InputJSON == "" {
		task.InputJSON = `{"mode":"image","prompt":"cat","config":{"channelId":"ch-1","model":"m1","count":"1"},"_exec":{"channelId":"ch-1","channelName":"渠道1","modelKey":"m1","mode":"image","capability":"image"}}`
	}
	if err := store.Create(task).Error; err != nil {
		t.Fatalf("seed task %s: %v", task.ID, err)
	}
}

func wave3RoutedCandidate(routeID, revID, channelID, channelModelID, modelKey, proto, capability, tierID string) *channelsvc.RoutedModel {
	routed := &channelsvc.RoutedModel{
		LogicalModel: channelsdto.LogicalModel{ID: "lm-1", Code: "logical-img", PricePolicy: "channel"},
		Revision:     channelsdto.LogicalModelRevision{ID: revID, LogicalModelID: "lm-1", Version: 2},
		Route:        channelsdto.LogicalModelRoute{ID: routeID, ChannelModelID: channelModelID},
		ChannelModel: channelsdto.ChannelModel{
			ID: channelModelID, ChannelID: channelID, ModelKey: modelKey, ChannelLabel: "渠道-" + channelID,
			Capability: capability, Protocol: proto, ProtocolRelease: wave3ProtocolDigest,
			PriceVersion: 1, CapabilityVersion: 1, Enabled: true,
		},
	}
	if tierID != "" {
		routed.PriceTier = &channelsdto.ChannelModelPriceTier{ID: tierID, Enabled: true}
	}
	return routed
}

// 同步自动切线：跳过缺价、workflow 线路与超限候选，命中可直切备线并在当前租约内原地更新（不退回 queued、不暂停）。
func TestRouteSwitchSkipsUnavailableCandidateToSyncSwitchInPlace(t *testing.T) {
	t.Run("skips unpriced, workflow, and over-limit candidates to sync-switch in running lease", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		lease := time.Now().Add(time.Minute)
		seedWave3RouteSwitchTask(t, store, &generationmodel.Task{
			ID:                     "task-multi-1",
			UserID:                 "u1",
			Type:                   "canvas_image",
			Status:                 taskstate.TaskStatusRunning,
			LeaseOwner:             "worker-1",
			LeaseExpiresAt:         &lease,
			LogicalModelID:         "lm-1",
			LogicalModelRevisionID: "rev-1",
			RouteID:                "route-orig",
			ChannelModelID:         "cm-orig",
			BillingOrderID:         "order-multi-1",
			ProviderDispatchState:  generationdto.ProviderDispatchPending,
		})

		candidates := []*channelsvc.RoutedModel{
			wave3RoutedCandidate("route-unpriced", "rev-2", "ch-2", "cm-2", "m2", "openai-image", "image", "tier-unpriced"),
			wave3RoutedCandidate("route-workflow", "rev-2", "ch-wf", "cm-wf", "wf-1", "runninghub-workflow-image", "image", "tier-wf"),
			wave3RoutedCandidate("route-overcap", "rev-2", "ch-3", "cm-3", "m3", "openai-image", "image", "tier-overcap"),
			wave3RoutedCandidate("route-direct", "rev-4", "ch-4", "cm-4", "m4", "openai-image", "image", "tier-direct"),
		}
		var applyCalls atomic.Int32
		getCh, getModel := wave3CandidateChannelDeps(candidates)
		registry := wave3ProtocolRegistry(t)
		svc := New(store, Deps{
			Identity: IdentityDeps{
				LockActiveUserTx: func(*gorm.DB, string) (bool, error) { return true, nil },
			},
			Channels: ChannelDeps{
				GetModelChannel: getCh,
				GetChannelModel: getModel,
				ResolveLogicalModelSelectionExcluding: func(_ *gorm.DB, _ Actor, _ string, _ map[string]any, _, _ string, exclude []string) (map[string]any, *channelsvc.RoutedModel, error) {
					excluded := map[string]bool{}
					for _, id := range exclude {
						excluded[id] = true
					}
					for _, c := range candidates {
						if !excluded[c.Route.ID] {
							return wave3CandidateResolvedInput(c, "image", map[string]any{"count": "1"}), c, nil
						}
					}
					return nil, nil, kernel.NewBusinessError(kernel.ReasonConflict, "无可用备用线路")
				},
				ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
			},
			Billing: BillingDeps{
				LockTaskSettlementAccountTx: func(*gorm.DB, string) error { return nil },
				ApplyRouteSwitch: func(_ *gorm.DB, req billingsvc.RouteSwitchRequest) (*billingsvc.RouteSwitchResult, error) {
					switch req.PriceTierID {
					case "tier-unpriced":
						return nil, billingsvc.ErrModelPriceNotConfigured
					case "tier-overcap":
						return nil, kernel.NewBusinessError(kernel.ReasonConflict, "备用线路报价超过已批准费用上限")
					case "tier-direct":
						applyCalls.Add(1)
						return &billingsvc.RouteSwitchResult{}, nil
					default:
						return nil, errors.New("unexpected tier " + req.PriceTierID)
					}
				},
			},
			Runtime: RuntimeDeps{
				ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
			},
		})

		task, err := generationrepository.NewStore(store).GetTask("task-multi-1")
		if err != nil || task == nil {
			t.Fatal(err)
		}
		handled, switchErr := svc.trySwitchFailedTaskRoute(context.Background(), task, "worker-1", generationsvc.ProtocolHTTPStatusError{StatusCode: 401, Body: "unauthorized"})
		if !handled || switchErr != nil {
			t.Fatalf("expected direct sync switch handled=true err=nil, got handled=%v err=%v", handled, switchErr)
		}
		stored, _ := generationrepository.NewStore(store).GetTask("task-multi-1")
		if stored.Status != taskstate.TaskStatusRunning || stored.LeaseOwner != "worker-1" ||
			stored.RouteID != "route-direct" || stored.LogicalModelRevisionID != "rev-4" {
			t.Fatalf("expected in-place running switch to route-direct (rev-4), got %+v", stored)
		}
		if applyCalls.Load() != 1 {
			t.Fatalf("apply=%d want 1", applyCalls.Load())
		}
		var attempt generationmodel.RouteAttempt
		if err := store.Where("task_id = ? AND route_id = ?", "task-multi-1", "route-orig").First(&attempt).Error; err != nil {
			t.Fatalf("load attempt: %v", err)
		}
		if attempt.DispatchState != "rejected_no_job" || attempt.FailureCode != "upstream_401" {
			t.Fatalf("unexpected attempt record: %+v", attempt)
		}
	})

	t.Run("video route switch reruns video processing admission and skips invalid candidate", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		lease := time.Now().Add(time.Minute)
		seedWave3RouteSwitchTask(t, store, &generationmodel.Task{
			ID:                    "task-video-admit-1",
			UserID:                "u1",
			Type:                  "canvas_video",
			Status:                taskstate.TaskStatusRunning,
			LeaseOwner:            "worker-v",
			LeaseExpiresAt:        &lease,
			LogicalModelID:        "lm-1",
			RouteID:               "route-v0",
			ChannelModelID:        "cm-v0",
			BillingOrderID:        "order-v1",
			ProviderDispatchState: generationdto.ProviderDispatchPending,
			InputJSON:             `{"mode":"video","prompt":"run","config":{"channelId":"ch-0","model":"v0","videoSeconds":"5"}}`,
		})
		processingProfile := &channelsvc.ModelCapabilityConfig{
			Video: &channelsvc.VideoCapabilityConfig{
				DefaultOperation: channelsvc.VideoProcessingOperationDepth,
				Processing:       &channelsvc.VideoProcessingConfig{FPSPolicy: channelsvc.VideoProcessingFPSKeepSource},
			},
		}
		processingJSON, _ := json.Marshal(processingProfile)
		cand1 := wave3RoutedCandidate("route-v-proc", "rev-v1", "ch-v1", "cm-v1", "v1", "openai-video", "video", "tier-v1")
		cand1.ChannelModel.CapabilityConfigJSON = string(processingJSON)
		cand2 := wave3RoutedCandidate("route-v-gen", "rev-v2", "ch-v2", "cm-v2", "v2", "openai-video", "video", "tier-v2")

		getCh, getModel := wave3CandidateChannelDeps([]*channelsvc.RoutedModel{cand1, cand2})
		registry := wave3ProtocolRegistry(t)
		svc := New(store, Deps{
			Identity: IdentityDeps{LockActiveUserTx: func(*gorm.DB, string) (bool, error) { return true, nil }},
			Channels: ChannelDeps{
				GetModelChannel: getCh,
				GetChannelModel: getModel,
				ResolveLogicalModelSelectionExcluding: func(_ *gorm.DB, _ Actor, _ string, _ map[string]any, _, _ string, exclude []string) (map[string]any, *channelsvc.RoutedModel, error) {
					excluded := map[string]bool{}
					for _, id := range exclude {
						excluded[id] = true
					}
					for _, c := range []*channelsvc.RoutedModel{cand1, cand2} {
						if !excluded[c.Route.ID] {
							return wave3CandidateResolvedInput(c, "video", map[string]any{"videoSeconds": "5"}), c, nil
						}
					}
					return nil, nil, errors.New("no more")
				},
				ResolveStoredChannelModelCapability: func(_ *gorm.DB, row ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
					if strings.TrimSpace(row.CapabilityConfigJSON) == "" {
						return &channelsvc.ModelCapabilityConfig{}, nil
					}
					var out channelsvc.ModelCapabilityConfig
					if err := json.Unmarshal([]byte(row.CapabilityConfigJSON), &out); err != nil {
						return nil, err
					}
					return &out, nil
				},
				ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
			},
			Billing: BillingDeps{
				LockTaskSettlementAccountTx: func(*gorm.DB, string) error { return nil },
				ApplyRouteSwitch: func(*gorm.DB, billingsvc.RouteSwitchRequest) (*billingsvc.RouteSwitchResult, error) {
					return &billingsvc.RouteSwitchResult{}, nil
				},
			},
			Runtime: RuntimeDeps{
				ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
			},
		})
		task, _ := generationrepository.NewStore(store).GetTask("task-video-admit-1")
		handled, err := svc.trySwitchFailedTaskRoute(context.Background(), task, "worker-v", errors.New("upstream 400"))
		if !handled || err != nil {
			t.Fatalf("expected video route switch to skip processing candidate and switch to cand2: handled=%v err=%v", handled, err)
		}
		stored, _ := generationrepository.NewStore(store).GetTask("task-video-admit-1")
		if stored.RouteID != "route-v-gen" || stored.Status != taskstate.TaskStatusRunning {
			t.Fatalf("expected running route-v-gen, got %+v", stored)
		}
	})
}

// 轮次预算过期/不足时直接拒绝切线，绝不进入暂停态。
func TestRouteSwitchBudgetExpiredFailsFastWithoutPause(t *testing.T) {
	store := testdb.OpenTestDB(t)
	lease := time.Now().Add(time.Minute)
	seedWave3RouteSwitchTask(t, store, &generationmodel.Task{
		ID:                    "task-budget-failfast",
		UserID:                "u1",
		Type:                  "canvas_image",
		Operation:             "text_to_image",
		AgentTurnID:           "turn-expired",
		Status:                taskstate.TaskStatusRunning,
		LeaseOwner:            "worker-b",
		LeaseExpiresAt:        &lease,
		LogicalModelID:        "lm-1",
		RouteID:               "route-1",
		ChannelModelID:        "cm-1",
		BillingOrderID:        "order-b1",
		ProviderDispatchState: generationdto.ProviderDispatchPending,
	})
	cand := wave3RoutedCandidate("route-2", "rev-2", "ch-2", "cm-2", "m2", "openai-image", "image", "tier-2")
	getCh, getModel := wave3CandidateChannelDeps([]*channelsvc.RoutedModel{cand})
	registry := wave3ProtocolRegistry(t)
	svc := New(store, Deps{
		Identity: IdentityDeps{LockActiveUserTx: func(*gorm.DB, string) (bool, error) { return true, nil }},
		Agent: AgentDeps{
			TurnBudgetLimits: func(*gorm.DB, string, string) (generationdto.TurnBudgetLimits, bool, error) {
				return generationdto.TurnBudgetLimits{
					MaxCreditsMicrocredits: 10_000_000,
					ExpiresAt:              time.Now().UTC().Add(-time.Minute),
				}, true, nil
			},
		},
		Channels: ChannelDeps{
			GetModelChannel: getCh,
			GetChannelModel: getModel,
			ResolveLogicalModelSelectionExcluding: func(_ *gorm.DB, _ Actor, _ string, _ map[string]any, _, _ string, exclude []string) (map[string]any, *channelsvc.RoutedModel, error) {
				for _, id := range exclude {
					if id == cand.Route.ID {
						return nil, nil, errors.New("exhausted")
					}
				}
				return wave3CandidateResolvedInput(cand, "image", map[string]any{"count": "1"}), cand, nil
			},
			ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
		},
		Billing: BillingDeps{
			LockTaskSettlementAccountTx: func(*gorm.DB, string) error { return nil },
			HeldCreditsForAgentTurn:     func(*gorm.DB, string, string) (int64, error) { return 0, nil },
			ApplyRouteSwitch: func(_ *gorm.DB, req billingsvc.RouteSwitchRequest) (*billingsvc.RouteSwitchResult, error) {
				if req.BeforeAdjust != nil {
					if err := req.BeforeAdjust(0); err != nil {
						return nil, err
					}
				}
				return &billingsvc.RouteSwitchResult{}, nil
			},
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
	})
	task, _ := generationrepository.NewStore(store).GetTask("task-budget-failfast")
	handled, err := svc.trySwitchFailedTaskRoute(context.Background(), task, "worker-b", errors.New("upstream 400"))
	var appErr *kernel.AppError
	if handled || !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("expired turn budget must reject switch cleanly: handled=%v err=%v", handled, err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask("task-budget-failfast")
	if stored.RouteID != "route-1" || stored.Status != taskstate.TaskStatusRunning {
		t.Fatalf("rejected switch must keep original route untouched: %+v", stored)
	}
}

// 免单逻辑模型任务（BillingOrderID == ""）同步原地切线并记录 RouteAttempt。
func TestRouteSwitchZeroCreditTask(t *testing.T) {
	store := testdb.OpenTestDB(t)
	lease := time.Now().Add(time.Minute)
	seedWave3RouteSwitchTask(t, store, &generationmodel.Task{
		ID:                     "task-free-1",
		UserID:                 "u1",
		Type:                   "canvas_image",
		Status:                 taskstate.TaskStatusRunning,
		LeaseOwner:             "worker-free",
		LeaseExpiresAt:         &lease,
		LogicalModelID:         "lm-1",
		LogicalModelRevisionID: "rev-1",
		RouteID:                "route-1",
		ChannelModelID:         "cm-1",
		BillingOrderID:         "",
		ProviderDispatchState:  generationdto.ProviderDispatchPending,
	})
	cand := wave3RoutedCandidate("route-free-2", "rev-free-2", "ch-2", "cm-2", "m2", "openai-image", "image", "")
	getCh, getModel := wave3CandidateChannelDeps([]*channelsvc.RoutedModel{cand})
	registry := wave3ProtocolRegistry(t)
	svc := New(store, Deps{
		Identity: IdentityDeps{LockActiveUserTx: func(*gorm.DB, string) (bool, error) { return true, nil }},
		Channels: ChannelDeps{
			GetModelChannel: getCh,
			GetChannelModel: getModel,
			ResolveLogicalModelSelectionExcluding: func(_ *gorm.DB, _ Actor, _ string, _ map[string]any, _, _ string, exclude []string) (map[string]any, *channelsvc.RoutedModel, error) {
				for _, id := range exclude {
					if id == cand.Route.ID {
						return nil, nil, errors.New("exhausted")
					}
				}
				return wave3CandidateResolvedInput(cand, "image", map[string]any{"count": "1"}), cand, nil
			},
			ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
	})
	task, _ := generationrepository.NewStore(store).GetTask("task-free-1")
	handled, err := svc.trySwitchFailedTaskRoute(context.Background(), task, "worker-free", errors.New("upstream 404"))
	if !handled || err != nil {
		t.Fatalf("zero-credit route switch failed: handled=%v err=%v", handled, err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask("task-free-1")
	if stored.Status != taskstate.TaskStatusRunning || stored.LeaseOwner != "worker-free" ||
		stored.RouteID != "route-free-2" || stored.LogicalModelRevisionID != "rev-free-2" {
		t.Fatalf("zero-credit switched task mismatch: %+v", stored)
	}
	attempted, err := generationrepository.NewStore(store).RouteAttemptRouteIDs("task-free-1", 1)
	if err != nil || len(attempted) != 1 || attempted[0] != "route-1" {
		t.Fatalf("expected failed route attempt recorded for route-1, got %v err=%v", attempted, err)
	}
}

// 验证上游 401/403/404/429 状态码触发分布式线路熔断上报（含 429 Retry-After 透传）。
func TestRecordTaskRouteUpstreamFailureReportsCircuitBreaker(t *testing.T) {
	type call struct {
		channelID      string
		channelModelID string
		statusCode     int
		retryAfter     time.Duration
	}
	var calls []call
	svc := New(nil, Deps{
		Channels: ChannelDeps{
			RecordRouteUpstreamFailure: func(_ context.Context, chID, cmID string, status int, _ string, retryAfter time.Duration) {
				calls = append(calls, call{channelID: chID, channelModelID: cmID, statusCode: status, retryAfter: retryAfter})
			},
		},
	})
	task := &generationdto.Task{
		ID: "task-cb", LogicalModelID: "lm-1", RouteID: "r-1", ChannelModelID: "cm-1",
		InputJSON: `{"_exec":{"channelId":"ch-1","modelKey":"m1"}}`,
	}
	svc.recordTaskRouteUpstreamFailure(context.Background(), task, generationsvc.ProtocolHTTPStatusError{StatusCode: 401})
	svc.recordTaskRouteUpstreamFailure(context.Background(), task, generationsvc.ProtocolHTTPStatusError{StatusCode: 404})
	svc.recordTaskRouteUpstreamFailure(context.Background(), task, generationsvc.ProtocolHTTPStatusError{StatusCode: 429, RetryAfter: 45 * time.Second})
	svc.recordTaskRouteUpstreamFailure(context.Background(), task, generationsvc.ProtocolHTTPStatusError{StatusCode: 500})
	// 动态策略熔断下所有上游 HTTP 状态码均上报给熔断策略引擎裁决（含 429 Retry-After 透传）。
	if len(calls) != 4 {
		t.Fatalf("expected 4 circuit breaker reports (401/404/429/500), got %+v", calls)
	}
	if calls[0].channelID != "ch-1" || calls[0].statusCode != 401 ||
		calls[1].channelModelID != "cm-1" || calls[1].statusCode != 404 ||
		calls[2].statusCode != 429 || calls[2].retryAfter != 45*time.Second ||
		calls[3].statusCode != 500 {
		t.Fatalf("unexpected circuit breaker calls: %+v", calls)
	}
}

// BLK-03 回归：
// 1. unified 策略下读取逻辑模型自身的 ReferenceVideoBilling 开关，不误读渠道行开关；
// 2. 通过权威入口 resolveAuthoritativeReferenceVideos 从 resources 表查询站内参考视频 duration_ms 覆写输入（忽略客户端伪造时长）；
// 3. 开启参考视频计费时拦截未探测外部链接。
func TestReserveTaskBillingBLK03AuthoritativeReferenceVideosAndUnifiedSwitch(t *testing.T) {
	t.Run("unified uses logical ReferenceVideoBilling and overwrites spoofed durationMs", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		now := time.Now().UTC()
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: "res-vid-1", UserID: "u1", Kind: "video", Status: storagedto.ResourceStatusReady,
			Provider: "s3", ObjectKey: "vid/res-vid-1.mp4", MimeType: "video/mp4",
			Size: 2048, Width: 1280, Height: 720, DurationMs: 7200,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed ready video resource: %v", err)
		}
		var capturedQuote billingsvc.QuoteRequest
		svc := New(store, Deps{
			Billing: BillingDeps{
				QuoteModelPrice: func(_ *gorm.DB, req billingsvc.QuoteRequest) error {
					capturedQuote = req
					return nil
				},
				ReserveBillingForModel: func(_ *gorm.DB, _ billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
					return &generationdto.BillingOrderView{ID: "ord-blk03", ReservedAmountMicrocredits: 1_000_000}, nil
				},
			},
		})
		// 客户端故意把 7.2s（应按 8s 计费）伪造为 1000ms（1s）；且渠道行关闭 ReferenceVideoBilling，仅逻辑模型 unified 开启。
		input := map[string]any{
			"mode": "video",
			"config": map[string]any{
				"channelId":    "ch-1",
				"model":        "m1",
				"priceTierId":  "tier-1",
				"videoSeconds": "5",
			},
			"referenceVideos": []any{
				map[string]any{"storageKey": "resource:res-vid-1", "durationMs": 1000},
			},
		}
		routed := &generationsvc.RoutedTaskSelection{
			Routed: &channelsvc.RoutedModel{
				LogicalModel: channelsdto.LogicalModel{ID: "lm-u", Code: "lm-u", PricePolicy: "unified", ReferenceVideoBilling: true},
				Revision:     channelsdto.LogicalModelRevision{ID: "rev-u", Version: 1},
				PriceTier:    &channelsdto.ChannelModelPriceTier{ID: "tier-1"},
			},
		}
		_, err := svc.reserveTaskBillingInTx(store, now, taskBillingReserveParams{
			Actor: Actor{ID: "u1"}, Req: generationsvc.CreateTaskRequest{IdempotencyKey: "k1"},
			TaskType: "canvas_video", Input: input,
			Channel:  channelsdto.ChannelRuntime{ID: "ch-1"},
			Row:      ChannelModel{ID: "cm-1", ChannelID: "ch-1", ModelKey: "m1", Capability: "video", ReferenceVideoBilling: false},
			ModelKey: "m1", RoutedSelection: routed, CreditsEnabled: true,
		})
		if err != nil {
			t.Fatalf("reserve with authoritative durationMs failed: %v", err)
		}
		// 7200ms 向上取整为 8 秒，覆写生效且报价收到权威秒数 8（非伪造的 1）。
		if capturedQuote.ReferenceVideoSeconds != 8 || capturedQuote.ReferenceVideoCount != 1 {
			t.Fatalf("expected authoritative referenceVideoSeconds=8 count=1, got %+v", capturedQuote)
		}
		refList, _ := input["referenceVideos"].([]any)
		refItem, _ := refList[0].(map[string]any)
		if refItem["durationMs"] != int64(7200) {
			t.Fatalf("expected input referenceVideos durationMs overwritten to 7200, got %#v", refItem["durationMs"])
		}
	})

	t.Run("unified ReferenceVideoBilling enabled rejects external unprobed video URL even with client durationMs", func(t *testing.T) {
		svc := New(nil, Deps{})
		input := map[string]any{
			"mode": "video",
			"config": map[string]any{
				"channelId":    "ch-1",
				"model":        "m1",
				"priceTierId":  "tier-1",
				"videoSeconds": "5",
			},
			"referenceVideos": []any{
				map[string]any{"url": "https://external.example.com/clip.mp4", "durationMs": 5000},
			},
		}
		routed := &generationsvc.RoutedTaskSelection{
			Routed: &channelsvc.RoutedModel{
				LogicalModel: channelsdto.LogicalModel{ID: "lm-u", Code: "lm-u", PricePolicy: "unified", ReferenceVideoBilling: true},
				PriceTier:    &channelsdto.ChannelModelPriceTier{ID: "tier-1"},
			},
		}
		_, err := svc.reserveTaskBillingInTx(nil, time.Now().UTC(), taskBillingReserveParams{
			Actor: Actor{ID: "u1"}, Req: generationsvc.CreateTaskRequest{IdempotencyKey: "k2"},
			TaskType: "canvas_video", Input: input,
			Channel:  channelsdto.ChannelRuntime{ID: "ch-1"},
			Row:      ChannelModel{ID: "cm-1", ChannelID: "ch-1", ModelKey: "m1", Capability: "video", ReferenceVideoBilling: false},
			ModelKey: "m1", RoutedSelection: routed, CreditsEnabled: true,
		})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("expected 400 external video URL rejection when ReferenceVideoBilling=true, got %v", err)
		}
	})

	t.Run("unified ReferenceVideoBilling disabled still enforces authority when channel ReferenceVideoBilling=true", func(t *testing.T) {
		svc := New(nil, Deps{
			Billing: BillingDeps{
				QuoteModelPrice: func(_ *gorm.DB, _ billingsvc.QuoteRequest) error { return nil },
				ReserveBillingForModel: func(_ *gorm.DB, _ billingsvc.ReserveBillingRequest) (*generationdto.BillingOrderView, error) {
					return &generationdto.BillingOrderView{ID: "ord-off", ReservedAmountMicrocredits: 1_000_000}, nil
				},
			},
		})
		input := map[string]any{
			"mode": "video",
			"config": map[string]any{
				"channelId":    "ch-1",
				"model":        "m1",
				"priceTierId":  "tier-1",
				"videoSeconds": "5",
			},
			"referenceVideos": []any{
				map[string]any{"url": "https://external.example.com/clip.mp4"},
			},
		}
		routed := &generationsvc.RoutedTaskSelection{
			Routed: &channelsvc.RoutedModel{
				LogicalModel: channelsdto.LogicalModel{ID: "lm-u-off", Code: "lm-u-off", PricePolicy: "unified", ReferenceVideoBilling: false},
				PriceTier:    &channelsdto.ChannelModelPriceTier{ID: "tier-1"},
			},
		}
		_, err := svc.reserveTaskBillingInTx(nil, time.Now().UTC(), taskBillingReserveParams{
			Actor: Actor{ID: "u1"}, Req: generationsvc.CreateTaskRequest{IdempotencyKey: "k3"},
			TaskType: "canvas_video", Input: input,
			Channel:  channelsdto.ChannelRuntime{ID: "ch-1"},
			Row:      ChannelModel{ID: "cm-1", ChannelID: "ch-1", ModelKey: "m1", Capability: "video", ReferenceVideoBilling: true},
			ModelKey: "m1", RoutedSelection: routed, CreditsEnabled: true,
		})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("unified model with channel ReferenceVideoBilling=true must enforce authoritative reference video, got %v", err)
		}
	})
}

// TestS3RateLimit429SyncRouteSwitchAndBusinessQuantity 验证 RC-03：
// 首条线路返回 429 → IsDefinitiveRejectionStatus(429)==true 且当次同步无感切线成功，透传 BusinessQuantity 且账单不为 uncertain。
func TestS3RateLimit429SyncRouteSwitchAndBusinessQuantity(t *testing.T) {
	if !taskstate.IsDefinitiveRejectionStatus(429) {
		t.Fatal("429 must be classified as definitive rejection")
	}
	store := testdb.OpenTestDB(t)
	lease := time.Now().Add(time.Minute)
	seedWave3RouteSwitchTask(t, store, &generationmodel.Task{
		ID:                    "task-429-switch",
		UserID:                "u1",
		Type:                  "canvas_video",
		Status:                taskstate.TaskStatusRunning,
		LeaseOwner:            "worker-429",
		LeaseExpiresAt:        &lease,
		LogicalModelID:        "lm-429",
		RouteID:               "route-orig",
		ChannelModelID:        "cm-orig",
		BillingOrderID:        "order-429",
		ProviderDispatchState: generationdto.ProviderDispatchPending,
		InputJSON:             `{"mode":"video","prompt":"run","config":{"channelId":"ch-orig","model":"v0","videoSeconds":"6"}}`,
	})
	cand2 := wave3RoutedCandidate("route-backup", "rev-2", "ch-backup", "cm-backup", "v1", "openai-video", "video", "tier-v1")
	getCh, getModel := wave3CandidateChannelDeps([]*channelsvc.RoutedModel{cand2})
	registry := wave3ProtocolRegistry(t)

	var recordedStatus int
	var gotBusinessQty int64
	svc := New(store, Deps{
		Identity: IdentityDeps{LockActiveUserTx: func(*gorm.DB, string) (bool, error) { return true, nil }},
		Channels: ChannelDeps{
			GetModelChannel: getCh,
			GetChannelModel: getModel,
			RecordRouteUpstreamFailure: func(_ context.Context, _, _ string, statusCode int, _ string, _ time.Duration) {
				recordedStatus = statusCode
			},
			ResolveLogicalModelSelectionExcluding: func(_ *gorm.DB, _ Actor, _ string, input map[string]any, _, _ string, exclude []string) (map[string]any, *channelsvc.RoutedModel, error) {
				for _, id := range exclude {
					if id == cand2.Route.ID {
						return nil, nil, kernel.NewBusinessError(kernel.ReasonConflict, "无可用备用线路")
					}
				}
				return wave3CandidateResolvedInput(cand2, "video", map[string]any{"videoSeconds": "6"}), cand2, nil
			},
			ResolveStoredChannelModelCapability: func(_ *gorm.DB, _ ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{}, nil
			},
			ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
		},
		Billing: BillingDeps{
			LockTaskSettlementAccountTx: func(*gorm.DB, string) error { return nil },
			ApplyRouteSwitch: func(_ *gorm.DB, req billingsvc.RouteSwitchRequest) (*billingsvc.RouteSwitchResult, error) {
				gotBusinessQty = req.BusinessQuantity
				return &billingsvc.RouteSwitchResult{}, nil
			},
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		},
	})

	task, err := generationrepository.NewStore(store).GetTask("task-429-switch")
	if err != nil || task == nil {
		t.Fatal(err)
	}
	err429 := generationsvc.ProtocolHTTPStatusError{StatusCode: 429, Body: "rate limited", RetryAfter: 30 * time.Second}
	svc.recordTaskRouteUpstreamFailure(context.Background(), task, err429)
	if recordedStatus != 429 {
		t.Fatalf("recordedStatus = %d, want 429", recordedStatus)
	}
	handled, switchErr := svc.trySwitchFailedTaskRoute(context.Background(), task, "worker-429", err429)
	if !handled || switchErr != nil {
		t.Fatalf("expected 429 sync switch handled=true err=nil, got handled=%v err=%v", handled, switchErr)
	}
	if task.RouteID != "route-backup" || gotBusinessQty != 6 {
		t.Fatalf("switched route=%s businessQty=%d, want route-backup / 6", task.RouteID, gotBusinessQty)
	}
}
