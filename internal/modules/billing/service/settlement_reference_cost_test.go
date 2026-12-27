package service

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func TestRefreshOrderCostFromStoredUsagePreservesReferenceVideoCost(t *testing.T) {
	t.Run("per_second_uses_generation_and_reference_seconds", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v-ref", "tier-ref", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
		source.ReferenceVideoBilling = true
		source.Tiers[0].ReferenceVideoUnitPriceMicrocredits = 3_000_000
		source.Tiers[0].CostPricing.ReferenceVideoUnitPriceMicrocredits = 2_000_000
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-ref": source}},
			Users:   defaultPricingUsers(),
		})
		seedChargeCredits(t, store, "u1", 100_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "refresh-ref-ps", ModelKey: "v-ref", Capability: "video",
			ChannelID: "chA", PriceTierID: "tier-ref", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
			ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-refresh-ps",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if err := refreshOrderCostFromStoredUsage(order); err != nil {
			t.Fatalf("refresh cost: %v", err)
		}
		// 对齐影策 A1 口径：带参考视频按秒成本 = 总秒数(5+3) × 参考视频成本单价(2 积分) = 16 积分。
		if order.CostBillingMode != billingdto.BillingModePerSecond || order.CostQuantity != 8 || order.CostAmountMicrocredits != 16_000_000 {
			t.Fatalf("refreshed per-second cost = %#v", order.BillingCostSnapshot)
		}
	})

	t.Run("token_uses_reference_output_token_cost", func(t *testing.T) {
		order := &billingdto.BillingOrder{
			ID: "bo-token-ref", Capability: "video", BillingMode: billingdto.BillingModeToken,
			ReferenceVideoBilled: true, VideoFormulaTokens: 108_000,
			BillingCostSnapshot: billingdto.BillingCostSnapshot{
				CostBillingMode: billingdto.BillingModeToken,
				CostPricing: pricevalue.CreditCostPricing{
					Configured: true, OutputTokenPriceMicrocredits: 100_000,
					ReferenceVideoOutputTokenPriceMicrocredits: 150_000,
				},
			},
		}
		if err := refreshOrderCostFromStoredUsage(order); err != nil {
			t.Fatalf("refresh token cost: %v", err)
		}
		// 108000 Token × 150000 微积分/百万 Token = 16200 微积分。
		if order.CostBillingMode != billingdto.BillingModeToken || order.CostQuantity != 108_000 || order.CostAmountMicrocredits != 16_200 {
			t.Fatalf("refreshed token cost = %#v", order.BillingCostSnapshot)
		}
	})
}

func TestReferenceVideoCostConsistentAcrossTerminalManualAndRestore(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := videoChargeChannelPricing("chA", "v-ref", "tier-ref", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
	source.ReferenceVideoBilling = true
	source.Tiers[0].ReferenceVideoUnitPriceMicrocredits = 3_000_000
	source.Tiers[0].CostPricing.ReferenceVideoUnitPriceMicrocredits = 2_000_000
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-ref": source}},
		Users:   defaultPricingUsers(),
	})
	seedChargeCredits(t, store, "u1", 200_000_000)
	reserve := func(key string) *billingdto.BillingOrder {
		t.Helper()
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: key, ModelKey: "v-ref", Capability: "video",
			ChannelID: "chA", PriceTierID: "tier-ref", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
			ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-" + key,
		})
		if err != nil {
			t.Fatalf("reserve %s: %v", key, err)
		}
		if !order.ReferenceVideoBilled || order.CostAmountMicrocredits != 16_000_000 || order.CostQuantity != 8 {
			t.Fatalf("reserve cost snapshot %s = %#v", key, order.BillingCostSnapshot)
		}
		return order
	}

	// 正常终态结算：证据提供生成秒数与参考秒数，成本与报价一致。
	terminal := reserve("ref-terminal")
	if err := finalizeOutcome(t, store, terminal.ID, billingdto.TaskSettlementOutcome{
		Status:   billingdto.TaskOutcomeSucceeded,
		Evidence: billingdto.SettlementEvidence{Capability: "video", VideoSeconds: 5, ReferenceVideoSeconds: 3, Delivered: true},
	}); err != nil {
		t.Fatalf("terminal finalize: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(terminal.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.CostQuantity != 8 || stored.CostAmountMicrocredits != 16_000_000 {
		t.Fatalf("terminal cost = %#v", stored.BillingCostSnapshot)
	}

	// 人工核对结算：订单已持久化参考视频事实，成本仍按 (5+3)×2M 重算。
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	manual := reserve("ref-manual")
	if err := MarkBillingUncertain(store, manual.ID, "人工核对"); err != nil {
		t.Fatalf("mark uncertain: %v", err)
	}
	if _, err := SettleUncertainBillingOrder(store, admin, manual.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, manual.ID), AmountMicrocredits: manual.ReservedAmountMicrocredits, Note: "人工核定",
	}, testTaskSnapshots()); err != nil {
		t.Fatalf("manual settle: %v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(manual.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.CostQuantity != 8 || stored.CostAmountMicrocredits != 16_000_000 {
		t.Fatalf("manual settle cost = %#v", stored.BillingCostSnapshot)
	}

	// 恢复补扣：退款后管理员显式补扣，成本与人工核对、正常终态一致。
	refunded := reserve("ref-restore")
	if err := finalizeOutcome(t, store, refunded.ID, billingdto.TaskSettlementOutcome{
		Status:   billingdto.TaskOutcomeFailed,
		Evidence: billingdto.SettlementEvidence{SubmissionOutcome: billingdto.SubmissionOutcomeNotSubmitted, UpstreamFailed: true},
	}); err != nil {
		t.Fatalf("refund prepare: %v", err)
	}
	if _, err := RestoreRefundedBillingCharge(store, admin, refunded.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, refunded.ID), AmountMicrocredits: refunded.ReservedAmountMicrocredits, Note: "恢复补扣",
	}, testTaskSnapshots()); err != nil {
		t.Fatalf("restore charge: %v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(refunded.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.CostQuantity != 8 || stored.CostAmountMicrocredits != 16_000_000 {
		t.Fatalf("restore cost = %#v", stored.BillingCostSnapshot)
	}
}

func TestTokenReferenceVideoManualSettlementCostUsesReferenceTokenPrice(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := videoChargeChannelPricing("chA", "v-token-ref", "tier-token-ref", billingdto.BillingModeToken, 0, 0)
	source.ReferenceVideoBilling = true
	tier := &source.Tiers[0]
	tier.OutputTokenPriceMicrocredits = 200_000
	tier.ReferenceVideoOutputTokenPriceMicrocredits = 300_000
	tier.CostPricing = pricevalue.CreditCostPricing{
		Configured: true, OutputTokenPriceMicrocredits: 100_000, ReferenceVideoOutputTokenPriceMicrocredits: 150_000,
	}
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-token-ref": source}},
		Users:   defaultPricingUsers(),
	})
	seedChargeCredits(t, store, "u1", 500_000_000)
	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "token-ref-manual", ModelKey: "v-token-ref", Capability: "video",
		ChannelID: "chA", PriceTierID: "tier-token-ref", Quantity: 5,
		Context:             map[string]string{"videoSeconds": "5", "vquality": "720p", "size": "16:9"},
		ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-token-ref-manual",
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if !order.ReferenceVideoBilled || order.VideoFormulaTokens <= 0 {
		t.Fatalf("token reference snapshot = %#v", order)
	}
	if err := MarkBillingUncertain(store, order.ID, "人工核对"); err != nil {
		t.Fatalf("mark uncertain: %v", err)
	}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	amount := order.ReservedAmountMicrocredits
	if order.ChargeLimitMicrocredits > 0 && order.ChargeLimitMicrocredits < amount {
		amount = order.ChargeLimitMicrocredits
	}
	if amount <= 0 {
		t.Fatalf("token reserved/charge limit = %d/%d", order.ReservedAmountMicrocredits, order.ChargeLimitMicrocredits)
	}
	if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, order.ID), AmountMicrocredits: amount, Note: "Token 人工核定",
	}, testTaskSnapshots()); err != nil {
		t.Fatalf("manual settle token: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	expectedCost := (order.VideoFormulaTokens*150_000 + 999_999) / 1_000_000
	if stored.Status != billingdto.BillingStatusSettled || stored.CostBillingMode != billingdto.BillingModeToken || stored.CostAmountMicrocredits != expectedCost {
		t.Fatalf("token manual settled cost = %#v want %d", stored.BillingCostSnapshot, expectedCost)
	}
}

func TestUnifiedAndManualSettlementReferenceVideoCost(t *testing.T) {
	t.Run("unified_fixed_request_with_per_second_reference_video_cost", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v-unified-ps", "tier-ps", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
		source.ReferenceVideoBilling = true
		source.Tiers[0].ReferenceVideoUnitPriceMicrocredits = 3_000_000
		source.Tiers[0].CostPricing.ReferenceVideoUnitPriceMicrocredits = 2_000_000
		logical := unifiedLogicalModel("lm-v-fixed", billingdto.BillingModeFixedRequest, 10_000_000)
		svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00v-unified-ps": source},
			map[string]*pricevalue.LogicalModelPricing{"lm-v-fixed": logical}, defaultPricingUsers())
		seedChargeCredits(t, store, "u1", 200_000_000)

		reserve := func(key string) *billingdto.BillingOrder {
			t.Helper()
			order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
				UserID: "u1", IdempotencyKey: key, ModelKey: "v-unified-ps", Capability: "video",
				ChannelID: "chA", PriceTierID: "tier-ps", LogicalModelID: "lm-v-fixed", PricePolicy: "unified",
				Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
				ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-" + key,
			})
			if err != nil {
				t.Fatalf("reserve %s: %v", key, err)
			}
			// 用户侧固定按次收 10 积分（Quantity=1）；供应商按秒成本 (5+3)×2M = 16 积分（CostQuantity=8）。
			if order.Quantity != 1 || order.BusinessQuantity != 5 || order.ReferenceVideoSeconds != 3 ||
				order.ReferenceVideoBilled || order.AmountMicrocredits != 10_000_000 {
				t.Fatalf("unified fixed order snapshot = %#v", order)
			}
			if order.CostBillingMode != billingdto.BillingModePerSecond || order.CostQuantity != 8 || order.CostAmountMicrocredits != 16_000_000 {
				t.Fatalf("unified fixed reserve cost = %#v", order.BillingCostSnapshot)
			}
			return order
		}

		// 正常终态结算（即便固定按次任务证据未重复传秒数，成本仍按已固化 BusinessQuantity+ReferenceVideoSeconds 重算）。
		terminal := reserve("unified-ps-terminal")
		if err := finalizeOutcome(t, store, terminal.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{Capability: "video", Delivered: true},
		}); err != nil {
			t.Fatalf("terminal finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(terminal.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 10_000_000 ||
			stored.CostQuantity != 8 || stored.CostAmountMicrocredits != 16_000_000 {
			t.Fatalf("terminal unified cost = %#v snapshot=%#v", stored, stored.BillingCostSnapshot)
		}

		// 人工核对结算：refreshOrderCostFromStoredUsage 必须按 BusinessQuantity=5 + ReferenceVideoSeconds=3 计算，不能错取 Quantity=1。
		admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
		manual := reserve("unified-ps-manual")
		if err := MarkBillingUncertain(store, manual.ID, "人工核对"); err != nil {
			t.Fatal(err)
		}
		if _, err := SettleUncertainBillingOrder(store, admin, manual.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: currentReviewVersion(t, store, manual.ID), AmountMicrocredits: 10_000_000, Note: "人工确认",
		}, testTaskSnapshots()); err != nil {
			t.Fatalf("manual settle: %v", err)
		}
		stored, _ = billingrepository.NewStore(store).GetBillingOrder(manual.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.CostQuantity != 8 || stored.CostAmountMicrocredits != 16_000_000 {
			t.Fatalf("manual unified cost = %#v", stored.BillingCostSnapshot)
		}

		// 退款后管理员恢复补扣同样保持一致成本。
		refunded := reserve("unified-ps-restore")
		if err := finalizeOutcome(t, store, refunded.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeFailed,
			Evidence: billingdto.SettlementEvidence{SubmissionOutcome: billingdto.SubmissionOutcomeNotSubmitted, UpstreamFailed: true},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := RestoreRefundedBillingCharge(store, admin, refunded.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: currentReviewVersion(t, store, refunded.ID), AmountMicrocredits: 10_000_000, Note: "恢复补扣",
		}, testTaskSnapshots()); err != nil {
			t.Fatalf("restore charge: %v", err)
		}
		stored, _ = billingrepository.NewStore(store).GetBillingOrder(refunded.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.CostQuantity != 8 || stored.CostAmountMicrocredits != 16_000_000 {
			t.Fatalf("restore unified cost = %#v", stored.BillingCostSnapshot)
		}
	})

	t.Run("unified_fixed_request_with_token_reference_video_cost", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v-unified-tok", "tier-tok", billingdto.BillingModeToken, 0, 0)
		source.ReferenceVideoBilling = true
		source.Tiers[0].OutputTokenPriceMicrocredits = 200_000
		source.Tiers[0].ReferenceVideoOutputTokenPriceMicrocredits = 300_000
		source.Tiers[0].CostPricing = pricevalue.CreditCostPricing{
			Configured: true, OutputTokenPriceMicrocredits: 100_000, ReferenceVideoOutputTokenPriceMicrocredits: 150_000,
		}
		logical := unifiedLogicalModel("lm-v-fixed-tok", billingdto.BillingModeFixedRequest, 10_000_000)
		svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00v-unified-tok": source},
			map[string]*pricevalue.LogicalModelPricing{"lm-v-fixed-tok": logical}, defaultPricingUsers())
		seedChargeCredits(t, store, "u1", 100_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "unified-tok-ref", ModelKey: "v-unified-tok", Capability: "video",
			ChannelID: "chA", PriceTierID: "tier-tok", LogicalModelID: "lm-v-fixed-tok", PricePolicy: "unified",
			Quantity: 5, Context: map[string]string{"videoSeconds": "5", "vquality": "720p", "size": "16:9"},
			ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-unified-tok-ref",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		// 5s 720p 16:9 纯生成为 108_000 tokens；包含 3s 参考视频后公式 Token 必须严格大于 108_000。
		if order.VideoFormulaTokens <= 108_000 {
			t.Fatalf("expected formula tokens including reference video > 108000, got %d", order.VideoFormulaTokens)
		}
		expectedCost := (order.VideoFormulaTokens*150_000 + 999_999) / 1_000_000
		if order.CostBillingMode != billingdto.BillingModeToken || order.CostAmountMicrocredits != expectedCost {
			t.Fatalf("reserve token ref cost = %#v want %d", order.BillingCostSnapshot, expectedCost)
		}
		if err := refreshOrderCostFromStoredUsage(order); err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if order.CostAmountMicrocredits != expectedCost {
			t.Fatalf("refreshed token ref cost = %d want %d", order.CostAmountMicrocredits, expectedCost)
		}
	})

	t.Run("manual_duration_ms_settlement_preserves_reference_video_revenue_and_cost", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v-manual-ref", "tier-ref", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
		source.ReferenceVideoBilling = true
		source.Tiers[0].ReferenceVideoUnitPriceMicrocredits = 3_000_000
		source.Tiers[0].CostPricing.ReferenceVideoUnitPriceMicrocredits = 2_000_000
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-manual-ref": source}},
			Users:   defaultPricingUsers(),
		})
		seedChargeCredits(t, store, "u1", 200_000_000)
		admin := usersdto.Actor{ID: "admin-1", Role: "admin"}

		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "manual-duration-ref", ModelKey: "v-manual-ref", Capability: "video",
			ChannelID: "chA", PriceTierID: "tier-ref", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
			ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-manual-duration-ref",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if err := MarkBillingUncertain(store, order.ID, "需按实测时长核对"); err != nil {
			t.Fatal(err)
		}
		// 实测生成 3500ms（上取整 4 秒）+ 参考视频 3 秒 = 7 秒：
		// 用户实收 7 × 3M = 21M（退回 3M），独立成本 (4+3) × 2M = 14M（CostQuantity = 7）。
		if _, err := SettleUncertainBillingOrder(store, admin, order.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: currentReviewVersion(t, store, order.ID), DurationMs: 3500, Note: "按实测生成时长核对",
		}, testTaskSnapshots()); err != nil {
			t.Fatalf("manual settle by durationMs: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.BusinessQuantity != 4 || stored.Quantity != 7 ||
			stored.ActualAmountMicrocredits != 21_000_000 || stored.RefundedAmountMicrocredits != 3_000_000 {
			t.Fatalf("manual durationMs revenue mismatch = %#v", stored)
		}
		if stored.CostQuantity != 7 || stored.CostAmountMicrocredits != 14_000_000 {
			t.Fatalf("manual durationMs cost mismatch = %#v", stored.BillingCostSnapshot)
		}

		// 已退款后按实测 durationMs 恢复补扣，收支与成本同样包含参考视频 3 秒。
		refunded, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "restore-duration-ref", ModelKey: "v-manual-ref", Capability: "video",
			ChannelID: "chA", PriceTierID: "tier-ref", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
			ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-restore-duration-ref",
		})
		if err != nil {
			t.Fatalf("reserve refunded: %v", err)
		}
		if err := finalizeOutcome(t, store, refunded.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeFailed,
			Evidence: billingdto.SettlementEvidence{SubmissionOutcome: billingdto.SubmissionOutcomeNotSubmitted, UpstreamFailed: true},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := RestoreRefundedBillingCharge(store, admin, refunded.ID, AdminSettlementEvidenceRequest{
			ReviewVersion: currentReviewVersion(t, store, refunded.ID), DurationMs: 3500, Note: "按实测时长恢复补扣",
		}, testTaskSnapshots()); err != nil {
			t.Fatalf("restore by durationMs: %v", err)
		}
		stored, _ = billingrepository.NewStore(store).GetBillingOrder(refunded.ID)
		if stored.Status != billingdto.BillingStatusSettled || stored.BusinessQuantity != 4 || stored.Quantity != 7 ||
			stored.ActualAmountMicrocredits != 21_000_000 || stored.CostQuantity != 7 || stored.CostAmountMicrocredits != 14_000_000 {
			t.Fatalf("restore durationMs order/cost = %#v snapshot=%#v", stored, stored.BillingCostSnapshot)
		}
	})

	t.Run("channel_reference_video_disabled_does_not_charge_reference_cost", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v-no-ref", "tier-no-ref", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
		source.ReferenceVideoBilling = false
		source.Tiers[0].CostPricing.ReferenceVideoUnitPriceMicrocredits = 2_000_000
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-no-ref": source}},
			Users:   defaultPricingUsers(),
		})
		seedChargeCredits(t, store, "u1", 100_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "no-ref-cost", ModelKey: "v-no-ref", Capability: "video",
			ChannelID: "chA", PriceTierID: "tier-no-ref", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
			ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-no-ref",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if order.CostQuantity != 5 || order.CostAmountMicrocredits != 5_000_000 {
			t.Fatalf("disabled reference video cost = %#v", order.BillingCostSnapshot)
		}
		if err := refreshOrderCostFromStoredUsage(order); err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if order.CostQuantity != 5 || order.CostAmountMicrocredits != 5_000_000 {
			t.Fatalf("refreshed disabled reference video cost = %#v", order.BillingCostSnapshot)
		}
	})
}
