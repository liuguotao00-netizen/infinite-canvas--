package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/testutil/testdb"
)

// TestP1_BA4_ActiveTaskAndUndeliveredNeverSettle 验证 B-A4：
// 1) ReconcileBillingOrderWithQuerier 在 TaskActive=true 时，即便 querier 返回终态成功也绝不提前实扣；
// 2) FinalizeTaskOutcomeInTx 收到 TaskOutcomeSucceeded 但 Delivered=false 时，严禁进入 settled，必须转 uncertain。
func TestP1_BA4_ActiveTaskAndUndeliveredNeverSettle(t *testing.T) {
	t.Run("reconcile_active_task_blocks_early_settle", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ba4-1", IdempotencyKey: "k-ba4-active", ReservedAmountMicrocredits: 1000, RequestHash: "h-ba4-1", TaskID: "task-ba4-active",
		}, 1000)
		if err := MarkBillingRunning(store, order.ID, "up-ba4-1"); err != nil {
			t.Fatal(err)
		}
		seedReviewTask(t, store, "task-ba4-active", "u-ba4-1", "running", order.ID)
		querier := &stubTaskQuerier{result: TaskExecutorQueryResult{
			Kind: TaskQueryTerminal, Status: billingdto.TaskOutcomeSucceeded, ProviderRequestID: "up-ba4-1",
			Evidence: billingdto.SettlementEvidence{Delivered: false, ProviderSubmitted: true},
		}}
		admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
		result, err := ReconcileBillingOrderWithQuerier(context.Background(), store, admin, order.ID, AdminReconcileBillingRequest{
			ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "执行中任务核查",
		}, querier, testTaskSnapshots())
		if err != nil {
			t.Fatalf("reconcile failed: %v", err)
		}
		if result.Outcome != "processing" || result.Reason != "task_active" || result.Status != billingdto.BillingStatusRunning {
			t.Fatalf("active task must stay processing/running, got %+v", result)
		}
		acc := orderAccount(t, store, "u-ba4-1")
		if acc.ReservedMicrocredits != 1000 {
			t.Fatalf("active task must keep reservation untouched, acc=%+v", acc)
		}
	})

	t.Run("finalize_succeeded_without_delivered_marks_uncertain", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ba4-2", IdempotencyKey: "k-ba4-undeliv", ReservedAmountMicrocredits: 1000, RequestHash: "h-ba4-2",
		}, 2000)
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status:            billingdto.TaskOutcomeSucceeded,
			ProviderRequestID: "up-ba4-2",
			Evidence:          billingdto.SettlementEvidence{Delivered: false},
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusUncertain {
			t.Fatalf("undelivered succeeded order must be uncertain, got %+v", stored)
		}
		acc := orderAccount(t, store, "u-ba4-2")
		if acc.ReservedMicrocredits != 1000 || acc.AvailableMicrocredits != 1000 {
			t.Fatalf("undelivered order must not settle funds, acc=%+v", acc)
		}
	})
}

// TestP1_HA2_SettleSupplementPrefersDedicatedPool 验证 H-A2：
// 超预授权补差（supplement > 0）优先扣减首选专用池可用余额，仍有缺口才扣减/透支通用池。
func TestP1_HA2_SettleSupplementPrefersDedicatedPool(t *testing.T) {
	store := testdb.OpenTestDB(t)
	userID := "u-ha2"
	// 通用池 1000，视频专用池 2500；预占 1000（全部从视频专用池冻结），视频专用池剩余可用 1500。
	seedPoolCredits(t, store, userID, billingdto.CreditPoolGeneral, 1000)
	seedPoolCredits(t, store, userID, billingdto.CreditPoolVideo, 2500)
	repo := billingrepository.NewStore(store)
	order, err := repo.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "k-ha2", RequestHash: "h-ha2",
		Capability: "video", Pool: string(billingdto.CreditPoolVideo),
		BillingMode: billingdto.BillingModeToken, OutputTokenPriceMicrocredits: 1_000_000,
		MultiplierBasisPoints: 10_000, ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
		BillingAccountID: billingdto.PersonalAccountID(userID),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// 实际用量 3000（超出预占 2000）：优先扣光视频专用池剩余可用 1500，再从通用池补扣 500。
	if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
		Status: billingdto.TaskOutcomeSucceeded,
		Evidence: billingdto.SettlementEvidence{
			Capability: "video", Delivered: true,
			TokenUsage: &billingdto.SettlementTokenUsage{OutputTokens: 3000, Available: true},
		},
	}); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	acc := orderAccount(t, store, userID)
	if acc.VideoReservedMicrocredits != 0 || acc.VideoAvailableMicrocredits != 0 || acc.AvailableMicrocredits != 500 {
		t.Fatalf("supplement must consume video pool first then general pool, got acc=%+v", acc)
	}
}

// TestP1_HA5_RouteSwitchBillingBoundaries 验证 H-A5 账务侧 3 处边界：
// 1) 跨模式从无上限 token 切入 per_second 必须锁定消费上限（ChargeLimitSet=true）；
// 2) 无上限 token 首次降价切线后保留初始 AuthorizedHoldLimitMicrocredits 基准，二次切回不误拒；
// 3) unified 切线同步更新 video_formula_tokens。
func TestP1_HA5_RouteSwitchBillingBoundaries(t *testing.T) {
	t.Run("cross_mode_to_per_second_locks_charge_limit", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		tokSrc := videoChargeChannelPricing("ch-tok", "v-tok", "t-tok", billingdto.BillingModeToken, 0, 0)
		tokSrc.Tiers[0].OutputTokenPriceMicrocredits = 500_000
		tokSrc.Tiers[0].CostPricing = pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 200_000}

		psSrc := videoChargeChannelPricing("ch-ps", "v-ps", "t-ps", billingdto.BillingModePerSecond, 10_000, 5_000)

		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{
				"ch-tok\x00v-tok": tokSrc,
				"ch-ps\x00v-ps":   psSrc,
			}},
			Users: defaultPricingUsers(),
		})
		seedChargeCredits(t, store, "u-ha5-1", 10_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u-ha5-1", IdempotencyKey: "k-ha5-1", ModelKey: "v-tok", Capability: "video",
			ChannelID: "ch-tok", PriceTierID: "t-tok", Quantity: 5,
			Context: map[string]string{"videoSeconds": "5", "vquality": "720p", "size": "16:9"}, TaskID: "task-ha5-1",
		})
		if err != nil {
			t.Fatalf("reserve token: %v", err)
		}
		if order.ChargeLimitSet {
			t.Fatalf("expected uncapped token order, got %+v", order)
		}
		var switched *RouteSwitchResult
		if err := store.Transaction(func(tx *gorm.DB) error {
			if err := LockTaskSettlementAccountInTx(tx, order.ID); err != nil {
				return err
			}
			res, swErr := svc.ApplyRouteSwitchInTx(tx, RouteSwitchRequest{
				OrderID: order.ID, TaskID: "task-ha5-1", UserID: "u-ha5-1", Capability: "video",
				PricePolicy: "channel", ChannelID: "ch-ps", ModelKey: "v-ps", PriceTierID: "t-ps",
				Quantity: 5, BusinessQuantity: 5, Context: map[string]string{"videoSeconds": "5"},
			})
			switched = res
			return swErr
		}); err != nil {
			t.Fatalf("switch to per_second: %v", err)
		}
		if !switched.Order.ChargeLimitSet || switched.Order.ChargeLimitMicrocredits <= 0 {
			t.Fatalf("cross-mode switch into per_second must lock ChargeLimit, got set=%v limit=%d", switched.Order.ChargeLimitSet, switched.Order.ChargeLimitMicrocredits)
		}
	})

	t.Run("uncapped_token_preserves_initial_authorized_hold_across_switches", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		mk := func(ch, model, tier string, outPrice int64) *billingdto.ChannelPricing {
			return &billingdto.ChannelPricing{
				ChannelID: ch, ModelKey: model, Capability: "text", BillingMode: billingdto.BillingModeToken,
				PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 1,
				Tiers: []billingdto.ChannelPriceTier{{
					ID: tier, Enabled: true, PriceConfigured: true, BillingMode: billingdto.BillingModeToken,
					InputTokenPriceMicrocredits: outPrice, OutputTokenPriceMicrocredits: outPrice,
				}},
			}
		}
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{
				"ch1\x00m1": mk("ch1", "m1", "t1", 1_000_000), // 预占 1000
				"ch2\x00m2": mk("ch2", "m2", "t2", 500_000),   // 降价预占 500
				"ch3\x00m3": mk("ch3", "m3", "t3", 900_000),   // 二次切回 900（<= 初始基准 1000）
			}},
			Users: defaultPricingUsers(),
		})
		seedPoolCredits(t, store, "u-ha5-2", billingdto.CreditPoolGeneral, 10_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u-ha5-2", IdempotencyKey: "k-ha5-2", ModelKey: "m1", Capability: "text",
			ChannelID: "ch1", PriceTierID: "t1", Quantity: 1000, TaskID: "task-ha5-2",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		initialHold := order.AuthorizedHoldLimitMicrocredits
		// 首次降价切线至 ch2（500）。
		if err := store.Transaction(func(tx *gorm.DB) error {
			if err := LockTaskSettlementAccountInTx(tx, order.ID); err != nil {
				return err
			}
			_, err := svc.ApplyRouteSwitchInTx(tx, RouteSwitchRequest{
				OrderID: order.ID, TaskID: "task-ha5-2", UserID: "u-ha5-2", Capability: "text",
				PricePolicy: "channel", ChannelID: "ch2", ModelKey: "m2", PriceTierID: "t2", Quantity: 1000,
			})
			return err
		}); err != nil {
			t.Fatalf("first downgrade switch: %v", err)
		}
		// 二次切线至 ch3（900 <= 初始基准 1000），不得被降价后的 500 误拒。
		var res2 *RouteSwitchResult
		if err := store.Transaction(func(tx *gorm.DB) error {
			if err := LockTaskSettlementAccountInTx(tx, order.ID); err != nil {
				return err
			}
			var swErr error
			res2, swErr = svc.ApplyRouteSwitchInTx(tx, RouteSwitchRequest{
				OrderID: order.ID, TaskID: "task-ha5-2", UserID: "u-ha5-2", Capability: "text",
				PricePolicy: "channel", ChannelID: "ch3", ModelKey: "m3", PriceTierID: "t3", Quantity: 1000,
			})
			return swErr
		}); err != nil {
			t.Fatalf("second switch within initial hold must succeed, got %v", err)
		}
		if res2.Order.AuthorizedHoldLimitMicrocredits != initialHold || res2.Order.ReservedAmountMicrocredits != 900 {
			t.Fatalf("unexpected second switch order: %+v", res2.Order)
		}
	})

	t.Run("unified_switch_updates_video_formula_tokens", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		srcA := videoChargeChannelPricing("chA", "vA", "tA", billingdto.BillingModeFixedRequest, 0, 5_000_000)
		srcB := videoChargeChannelPricing("chB", "vB", "tB", billingdto.BillingModeToken, 0, 0)
		srcB.Tiers[0].OutputTokenPriceMicrocredits = 200_000
		srcB.Tiers[0].CostPricing = pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 100_000}
		logical := unifiedLogicalModel("lm-ha5-u", billingdto.BillingModeFixedRequest, 10_000_000)

		svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{
			"chA\x00vA": srcA,
			"chB\x00vB": srcB,
		}, map[string]*pricevalue.LogicalModelPricing{"lm-ha5-u": logical}, defaultPricingUsers())
		seedChargeCredits(t, store, "u-ha5-3", 50_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u-ha5-3", IdempotencyKey: "k-ha5-3", ModelKey: "vA", Capability: "video",
			ChannelID: "chA", PriceTierID: "tA", LogicalModelID: "lm-ha5-u", PricePolicy: "unified",
			Quantity: 5, Context: map[string]string{"videoSeconds": "5"}, TaskID: "task-ha5-3",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		var switched *RouteSwitchResult
		if err := store.Transaction(func(tx *gorm.DB) error {
			if err := LockTaskSettlementAccountInTx(tx, order.ID); err != nil {
				return err
			}
			var swErr error
			switched, swErr = svc.ApplyRouteSwitchInTx(tx, RouteSwitchRequest{
				OrderID: order.ID, TaskID: "task-ha5-3", UserID: "u-ha5-3", Capability: "video",
				LogicalModelID: "lm-ha5-u", PricePolicy: "unified",
				ChannelID: "chB", ModelKey: "vB", PriceTierID: "tB", Quantity: 5, BusinessQuantity: 5,
				Context: map[string]string{"videoSeconds": "5", "vquality": "1080p", "size": "16:9"},
			})
			return swErr
		}); err != nil {
			t.Fatalf("unified switch: %v", err)
		}
		if switched.Order.VideoFormulaTokens <= 0 || switched.Order.VideoFormulaTokens == order.VideoFormulaTokens {
			t.Fatalf("unified switch must update video_formula_tokens, old=%d new=%d", order.VideoFormulaTokens, switched.Order.VideoFormulaTokens)
		}
	})
}

// TestP1_MA2_ManualReviewFixes 验证 M-A2：
// 1) Token 人工核定写回 Quantity / TokenPriceRule / UncappedAmountMicrocredits；
// 2) image_usage 零参按 ImageUsageJSON 结算；
// 3) 团队已退款补扣返回 4xx kernel.BadRequest。
func TestP1_MA2_ManualReviewFixes(t *testing.T) {
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}

	t.Run("token_manual_settlement_persists_quantity_rule_and_uncapped", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ma2-1", IdempotencyKey: "k-ma2-tok", Capability: "text", BillingMode: billingdto.BillingModeToken,
			ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
			InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 2_000_000,
			MultiplierBasisPoints: 10_000, RequestHash: "h-ma2-1",
		}, 10_000)
		if err := MarkBillingUncertain(store, order.ID, "待核对"); err != nil {
			t.Fatal(err)
		}
		if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: currentReviewVersion(t, store, order.ID),
			InputTokens:   1000, OutputTokens: 2000, Note: "按实际用量核定",
		}, testTaskSnapshots()); err != nil {
			t.Fatalf("settle token: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		// 1000*1 + 2000*2 = 5000；Quantity = OutputTokens = 2000；UncappedAmountMicrocredits = 5000。
		if stored.Status != billingdto.BillingStatusSettled || stored.Quantity != 2000 || stored.UncappedAmountMicrocredits != 5000 || stored.ActualAmountMicrocredits != 5000 {
			t.Fatalf("token manual settle fields mismatch: %+v", stored)
		}
	})

	t.Run("image_usage_zero_param_settles_from_image_usage_json", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		pricingRaw, _ := json.Marshal(&pricevalue.ImagePricing{
			InputPriceMicrocredits: 500, FreeInputImages: 0,
			OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 1_000_000, UnitPriceMicrocredits: 2000}},
		})
		usageRaw, _ := json.Marshal(&billingdto.ImageBillingUsage{
			InputImages: 1,
			Outputs:     []billingdto.ImageOutputUsage{{Index: 0, Width: 512, Height: 512}},
			Source:      "provider",
		})
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ma2-2", IdempotencyKey: "k-ma2-img", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
			ReservedAmountMicrocredits: 5000, AmountMicrocredits: 5000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 5000,
			ImagePricingJSON: string(pricingRaw), ImageUsageJSON: string(usageRaw), ImageMaxOutputImages: 2,
			MultiplierBasisPoints: 10_000, RequestHash: "h-ma2-2",
		}, 10_000)
		if err := MarkBillingUncertain(store, order.ID, "待核对"); err != nil {
			t.Fatal(err)
		}
		if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: currentReviewVersion(t, store, order.ID), Note: "按已存图片用量核定",
		}, testTaskSnapshots()); err != nil {
			t.Fatalf("zero-param image_usage settle failed: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 2500 || stored.Quantity != 1 {
			t.Fatalf("image_usage zero-param settled order mismatch: %+v", stored)
		}
	})

	t.Run("team_refunded_restore_returns_4xx_bad_request", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u-ma2-3", TeamID: "team-1", IdempotencyKey: "k-ma2-team",
			ReservedAmountMicrocredits: 1000, RequestHash: "h-ma2-3",
		}, 2000)
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeFailed, Reason: "先退款",
		}); err != nil {
			t.Fatal(err)
		}
		_, err := RestoreRefundedBillingCharge(store, admin, order.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: currentReviewVersion(t, store, order.ID), AmountMicrocredits: 1000, Note: "尝试补扣团队单",
		}, testTaskSnapshots())
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonInvalidArgument {
			t.Fatalf("team refunded restore must return 4xx BadRequest AppError, got %T %v", err, err)
		}
	})
}
