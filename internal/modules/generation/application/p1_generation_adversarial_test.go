package application

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
	"mfncanvas/internal/testutil/testdb"
)

func seedP1RefundedOrder(t *testing.T, store *gorm.DB, order billingdto.BillingOrder, initBalance int64) *billingdto.BillingOrder {
	t.Helper()
	repo := billingrepository.NewStore(store)
	if initBalance > 0 {
		if _, err := repo.AddPoolAvailable(order.UserID, billingdto.CreditPoolGeneral, initBalance); err != nil {
			t.Fatal(err)
		}
	}
	order.BillingAccountID = billingdto.PersonalAccountID(order.UserID)
	order.MultiplierBasisPoints = 10_000
	reserved, err := repo.ReserveBillingOrder(&order)
	if err != nil {
		t.Fatalf("reserve order: %v", err)
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		return (billingsvc.SettlementSources{}).FinalizeTaskOutcomeInTx(tx, reserved.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeFailed,
			Reason:   "先退款",
			Evidence: billingdto.SettlementEvidence{SubmissionOutcome: billingdto.SubmissionOutcomeNotSubmitted},
		})
	}); err != nil {
		t.Fatalf("refund order: %v", err)
	}
	return reserved
}

// TestP1_BA1_MediaRecoveryChargeRestoresRefundedOrder 验证 B-A1：
// 管理员选择 refundedBilling="charge" 恢复已退款媒体任务时：
// 1) 余额充足：同一事务写任务 succeeded + RestoreRefundedOrderChargeInTx 实扣并写审计；
// 2) 余额不足：事务报错回滚，任务保持非 succeeded、账单保持 refunded，绝不白送。
func TestP1_BA1_MediaRecoveryChargeRestoresRefundedOrder(t *testing.T) {
	prevKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "p1-ba1-media-secret"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prevKey })

	makeService := func(store *gorm.DB) Service {
		return New(store, Deps{
			Billing: BillingDeps{
				GetBillingOrder: func(tx *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
					o, err := billingsvc.GetBillingOrder(tx, orderID)
					if err != nil || o == nil {
						return nil, err
					}
					return BillingOrderViewFromBilling(o), nil
				},
				LockTaskSettlementAccountTx: billingsvc.LockTaskSettlementAccountInTx,
				FinalizeTaskOutcomeInTx:     (billingsvc.SettlementSources{}).FinalizeTaskOutcomeInTx,
			},
			Admin: AdminDeps{
				AdminCheck: func(actor Actor) error { return nil },
			},
			Storage: StorageDeps{
				GetReadyResource: func(_ *gorm.DB, _, resourceID string) (generationdto.ReadyResource, error) {
					return generationdto.ReadyResource{ID: resourceID, MimeType: "image/png", Width: 512, Height: 512}, nil
				},
				SaveGenerationAsset: func(_ *gorm.DB, _, _, _, _, _ string, _ map[string]any) error {
					return nil
				},
			},
		})
	}

	t.Run("sufficient_balance_charges_and_succeeds", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedP1RefundedOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ba1-ok", IdempotencyKey: "k-ba1-ok", RequestHash: "h-ba1-ok",
			Capability: "image", BillingMode: billingdto.BillingModeFixedRequest,
			ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, TaskID: "task-ba1-ok",
		}, 1500)
		task := &generationdto.Task{
			ID: "task-ba1-ok", UserID: "u-ba1-ok", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
			BillingOrderID: order.ID, ProviderRequestID: "up-ba1-ok", RouteRun: 1,
		}
		createRunningTaskForExecutionTest(t, store, task)
		svc := makeService(store)
		result := map[string]any{"media": []any{map[string]any{"mediaType": "image", "url": "/api/resources/res-ba1-ok/file", "storageKey": "resource:res-ba1-ok"}}}
		if err := svc.succeedUnifiedTaskWithMediaRecovery(context.Background(), task, "worker-exec", result, 100, mediaRecoveryBillingDecision{
			RefundedBilling: generationsvc.RefundedBillingCharge, ActorID: "admin-1", ActorRole: "admin",
		}); err != nil {
			t.Fatalf("media recovery charge failed: %v", err)
		}
		storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if storedOrder.Status != billingdto.BillingStatusSettled || storedOrder.ActualAmountMicrocredits != 1000 {
			t.Fatalf("expected settled order after media recovery charge, got %+v", storedOrder)
		}
		storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
		if storedTask.Status != taskstate.TaskStatusSucceeded {
			t.Fatalf("expected succeeded task, got %+v", storedTask)
		}
	})

	t.Run("insufficient_balance_rolls_back_and_does_not_deliver_free", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedP1RefundedOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ba1-low", IdempotencyKey: "k-ba1-low", RequestHash: "h-ba1-low",
			Capability: "image", BillingMode: billingdto.BillingModeFixedRequest,
			ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, TaskID: "task-ba1-low",
		}, 1000)
		// 用户花掉 800，只剩 200。
		if _, err := billingrepository.NewStore(store).ConsumePoolCreditsWithLedger("u-ba1-low", billingdto.CreditPoolGeneral, 800, billingdto.CreditLedgerEntry{
			Type: billingdto.CreditLedgerConsume, Note: "其他消费",
		}); err != nil {
			t.Fatal(err)
		}
		task := &generationdto.Task{
			ID: "task-ba1-low", UserID: "u-ba1-low", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
			BillingOrderID: order.ID, ProviderRequestID: "up-ba1-low", RouteRun: 1,
		}
		createRunningTaskForExecutionTest(t, store, task)
		svc := makeService(store)
		result := map[string]any{"media": []any{map[string]any{"mediaType": "image", "storageKey": "resource:res-ba1-low"}}}
		if err := svc.succeedUnifiedTaskWithMediaRecovery(context.Background(), task, "worker-exec", result, 100, mediaRecoveryBillingDecision{
			RefundedBilling: generationsvc.RefundedBillingCharge, ActorID: "admin-1", ActorRole: "admin",
		}); err == nil {
			t.Fatal("insufficient balance must fail and roll back")
		}
		storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if storedOrder.Status != billingdto.BillingStatusRefunded {
			t.Fatalf("order must remain refunded on rollback, got %+v", storedOrder)
		}
		storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
		if storedTask.Status == taskstate.TaskStatusSucceeded {
			t.Fatalf("task must not become succeeded when charge fails, got %+v", storedTask)
		}
	})
}

// TestP1_BA5_CompleteRecoveredTaskByBillingMode 验证 B-A5：
// fixed_request 与 token 已退款视频任务恢复补扣按 BillingMode 构造请求（不再无条件塞 DurationMs 致 400）。
func TestP1_BA5_CompleteRecoveredTaskByBillingMode(t *testing.T) {
	makeSvc := func(store *gorm.DB) Service {
		return New(store, Deps{
			Billing: BillingDeps{
				GetBillingOrder: func(tx *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
					o, err := billingsvc.GetBillingOrder(tx, orderID)
					if err != nil || o == nil {
						return nil, err
					}
					return BillingOrderViewFromBilling(o), nil
				},
				LockTaskSettlementAccountTx: billingsvc.LockTaskSettlementAccountInTx,
				FinalizeTaskOutcomeInTx:     (billingsvc.SettlementSources{}).FinalizeTaskOutcomeInTx,
			},
		})
	}
	admin := Actor{ID: "admin-1", Role: "admin"}

	t.Run("fixed_request_video_restore_does_not_fail_with_duration_ms", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedP1RefundedOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ba5-fixed", IdempotencyKey: "k-ba5-fixed", RequestHash: "h-ba5-fixed",
			Capability: "video", BillingMode: billingdto.BillingModeFixedRequest,
			ReservedAmountMicrocredits: 8000, AmountMicrocredits: 8000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 8000, TaskID: "task-ba5-fixed",
		}, 10_000)
		task := &generationdto.Task{
			ID: "task-ba5-fixed", UserID: "u-ba5-fixed", Type: "canvas_video", Status: taskstate.TaskStatusFailed,
			BillingOrderID: order.ID, ProviderRequestID: "up-ba5-fixed",
			InputJSON: `{"videoSeconds":"5","_exec":{"capability":"video","videoSeconds":"5"}}`,
		}
		if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
			t.Fatal(err)
		}
		svc := makeSvc(store)
		settled, err := svc.completeRecoveredTask(context.Background(), admin, task, map[string]any{
			"media": []any{map[string]any{"mediaType": "video", "url": "https://example.com/v.mp4"}},
		}, true)
		if err != nil {
			t.Fatalf("fixed_request recovered task charge failed: %v", err)
		}
		if !settled {
			t.Fatal("expected settled=true for fixed_request recovered charge")
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 8000 {
			t.Fatalf("unexpected fixed_request order: %+v", stored)
		}
	})

	t.Run("token_video_restore_uses_amount_or_tokens", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedP1RefundedOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ba5-tok", IdempotencyKey: "k-ba5-tok", RequestHash: "h-ba5-tok",
			Capability: "video", BillingMode: billingdto.BillingModeToken,
			OutputTokenPriceMicrocredits: 200_000, ReservedAmountMicrocredits: 5000, AmountMicrocredits: 5000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 5000, TaskID: "task-ba5-tok",
		}, 10_000)
		task := &generationdto.Task{
			ID: "task-ba5-tok", UserID: "u-ba5-tok", Type: "canvas_video", Status: taskstate.TaskStatusFailed,
			BillingOrderID: order.ID, ProviderRequestID: "up-ba5-tok",
			InputJSON: `{"videoSeconds":"5","_exec":{"capability":"video","videoSeconds":"5"}}`,
		}
		if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
			t.Fatal(err)
		}
		svc := makeSvc(store)
		settled, err := svc.completeRecoveredTask(context.Background(), admin, task, map[string]any{
			"media": []any{map[string]any{"mediaType": "video", "url": "https://example.com/v2.mp4"}},
		}, true)
		if err != nil {
			t.Fatalf("token recovered task charge failed: %v", err)
		}
		if !settled {
			t.Fatal("expected settled=true for token recovered charge")
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 5000 {
			t.Fatalf("unexpected token order: %+v", stored)
		}
	})
}

// TestP1_HA6_HandleExecutionFailureEvidenceAndSendingGuard 验证 H-A6：
// 1) handleExecutionFailure 必须先定齐 evidence 再落库（DB 中持久化 UpstreamFailed=true）；
// 2) ProviderDispatchState=sending/unknown 时绝不被 UpstreamFailed=true 覆盖走静默退款，必须转 uncertain。
func TestP1_HA6_HandleExecutionFailureEvidenceAndSendingGuard(t *testing.T) {
	t.Run("sending_state_never_overwritten_with_upstream_failed", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := &billingdto.BillingOrder{
			UserID: "u-ha6-1", IdempotencyKey: "k-ha6-1", RequestHash: "h-ha6-1",
			ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
			BillingAccountID: billingdto.PersonalAccountID("u-ha6-1"), MultiplierBasisPoints: 10_000,
		}
		repo := billingrepository.NewStore(store)
		if _, err := repo.AddPoolAvailable("u-ha6-1", billingdto.CreditPoolGeneral, 1000); err != nil {
			t.Fatal(err)
		}
		reserved, err := repo.ReserveBillingOrder(order)
		if err != nil {
			t.Fatal(err)
		}
		task := &generationdto.Task{
			ID: "task-ha6-1", UserID: "u-ha6-1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
			BillingOrderID: reserved.ID, ProviderDispatchState: generationdto.ProviderDispatchSending,
		}
		createRunningTaskForExecutionTest(t, store, task)
		svc := New(store, Deps{
			Billing: BillingDeps{
				LockTaskSettlementAccountTx:  billingsvc.LockTaskSettlementAccountInTx,
				FinalizeTaskOutcomeInTx:      (billingsvc.SettlementSources{}).FinalizeTaskOutcomeInTx,
				BillingFailureRequiresReview: func(_ *gorm.DB, _, _ string, _ error) bool { return false },
			},
		})
		_ = svc.handleExecutionFailure(store, task, errors.New("plain error"), false, false)
		storedOrder, _ := repo.GetBillingOrder(reserved.ID)
		if storedOrder.Status != billingdto.BillingStatusUncertain {
			t.Fatalf("sending task failure must mark billing uncertain (not refunded), got %+v", storedOrder)
		}
		storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
		ev := billingdto.DecodeSettlementEvidence(storedTask.SettlementEvidenceJSON)
		if ev.UpstreamFailed || ev.SubmissionOutcome != billingdto.SubmissionOutcomeUnknown {
			t.Fatalf("sending task persisted evidence must not set UpstreamFailed=true, got %+v", ev)
		}
	})

	t.Run("not_submitted_persists_upstream_failed_before_mark_terminal", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := &billingdto.BillingOrder{
			UserID: "u-ha6-2", IdempotencyKey: "k-ha6-2", RequestHash: "h-ha6-2",
			ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
			BillingAccountID: billingdto.PersonalAccountID("u-ha6-2"), MultiplierBasisPoints: 10_000,
		}
		repo := billingrepository.NewStore(store)
		if _, err := repo.AddPoolAvailable("u-ha6-2", billingdto.CreditPoolGeneral, 1000); err != nil {
			t.Fatal(err)
		}
		reserved, err := repo.ReserveBillingOrder(order)
		if err != nil {
			t.Fatal(err)
		}
		task := &generationdto.Task{
			ID: "task-ha6-2", UserID: "u-ha6-2", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
			BillingOrderID: reserved.ID, ProviderDispatchState: generationdto.ProviderDispatchPending,
		}
		createRunningTaskForExecutionTest(t, store, task)
		svc := New(store, Deps{
			Billing: BillingDeps{
				LockTaskSettlementAccountTx:  billingsvc.LockTaskSettlementAccountInTx,
				FinalizeTaskOutcomeInTx:      (billingsvc.SettlementSources{}).FinalizeTaskOutcomeInTx,
				BillingFailureRequiresReview: func(_ *gorm.DB, _, _ string, _ error) bool { return false },
			},
		})
		_ = svc.handleExecutionFailure(store, task, kernel.BadRequest("参数非法"), false, false)
		storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
		ev := billingdto.DecodeSettlementEvidence(storedTask.SettlementEvidenceJSON)
		if !ev.UpstreamFailed {
			t.Fatalf("persisted task evidence must include UpstreamFailed=true before MarkTerminalState, got %+v", ev)
		}
		storedOrder, _ := repo.GetBillingOrder(reserved.ID)
		if storedOrder.Status != billingdto.BillingStatusRefunded {
			t.Fatalf("confirmed not_submitted failure should refund, got %+v", storedOrder)
		}
	})
}

// TestP1_HA5_CandidateRouteReferenceVideoRequiresPositiveSeconds 验证 H-A5：
// 目标备线开启 ReferenceVideoBilling 且输入含参考视频但缺少有效参考视频时长（0 秒）时拒绝切入。
func TestP1_HA5_CandidateRouteReferenceVideoRequiresPositiveSeconds(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{
		Channels: ChannelDeps{
			IsDeclarativeProtocol:  func(string) (bool, error) { return true, nil },
			ValidateTaskCapability: func(*gorm.DB, map[string]any) error { return nil },
			ResolveStoredChannelModelCapability: func(*gorm.DB, ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
				return &channelsvc.ModelCapabilityConfig{}, nil
			},
		},
		Runtime: RuntimeDeps{
			ProtocolRegistry: func() (*protocol.Registry, error) { return nil, nil },
		},
	})
	task := &generationdto.Task{
		ID: "task-ha5-ref", UserID: "u-ha5-ref", Type: "canvas_video",
		BillingOrderID: "bo-ha5-ref", LogicalModelID: "lm-ha5-ref",
		InputJSON: `{"videoSeconds":"5","referenceVideos":[{"url":"https://example.com/ext.mp4"}],"_exec":{"capability":"video","videoSeconds":"5"}}`,
	}
	resolvedInput := map[string]any{
		"videoSeconds":    "5",
		"referenceVideos": []any{map[string]any{"url": "https://example.com/ext.mp4"}},
		"config":          map[string]any{"interfaceType": "video-proto", "channelId": "ch-2", "model": "v-2"},
	}
	routed := &channelsvc.RoutedModel{
		LogicalModel: channelsdto.LogicalModel{ID: "lm-ha5-ref", PricePolicy: "channel"},
		Route:        channelsdto.LogicalModelRoute{ID: "route-2"},
		ChannelModel: channelsdto.ChannelModel{
			ID: "cm-2", ChannelID: "ch-2", ModelKey: "v-2", Capability: "video",
			Protocol: "video-proto", ReferenceVideoBilling: true,
			PriceTiers: []channelsdto.ChannelModelPriceTier{{ID: "tier-2", Enabled: true}},
		},
	}
	if _, err := svc.buildRouteSwitchCandidate(store, task, resolvedInput, routed); err == nil {
		t.Fatal("candidate route with ReferenceVideoBilling=true and unprobed/zero-second reference video must be rejected")
	}
}

// TestP1_HA1_DirectTextRouteSwitchForwardsBusinessQuantity 验证 H-A1：
// directTextRouteSwitchRequest 必须透传 BusinessQuantity。
func TestP1_HA1_DirectTextRouteSwitchForwardsBusinessQuantity(t *testing.T) {
	tier := channelsdto.ChannelModelPriceTier{
		ID: "tier-text-1", Enabled: true, PriceConfigured: true, BillingMode: "token",
		InputTokenPriceMicrocredits: 100, OutputTokenPriceMicrocredits: 200,
	}
	sel := &directTextRouteSelection{
		logicalModelID: "lm-text-1",
		routeInput:     map[string]any{"prompt": "hello", "config": map[string]any{"priceTierId": "tier-text-1"}},
		routed: &channelsvc.RoutedModel{
			LogicalModel: channelsdto.LogicalModel{ID: "lm-text-1", PricePolicy: "channel"},
			ChannelModel: channelsdto.ChannelModel{
				ID: "cm-text-1", ChannelID: "ch-text-1", ModelKey: "gpt-text", Capability: "text",
				PriceConfigured: true, BillingMode: "token",
				PriceTiers: []channelsdto.ChannelModelPriceTier{tier},
			},
		},
		routeCtx: resolvedRouteContext{
			channel: channelsdto.ChannelRuntime{ID: "ch-text-1"},
			row:     ChannelModel{ID: "cm-text-1", ChannelID: "ch-text-1", ModelKey: "gpt-text", Capability: "text"},
		},
	}
	quoteReq, err := directTextQuoteRequest("u-ha1", sel)
	if err != nil {
		t.Fatalf("directTextQuoteRequest: %v", err)
	}
	switchReq, err := directTextRouteSwitchRequest("bo-ha1", "u-ha1", sel)
	if err != nil {
		t.Fatalf("directTextRouteSwitchRequest: %v", err)
	}
	if switchReq.BusinessQuantity != quoteReq.BusinessQuantity {
		t.Fatalf("BusinessQuantity not forwarded: got %d want %d", switchReq.BusinessQuantity, quoteReq.BusinessQuantity)
	}
}
