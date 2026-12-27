package service

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func videoChargeChannelPricing(channelID, modelKey, tierID, billingMode string, unitPrice, costPrice int64) *billingdto.ChannelPricing {
	return &billingdto.ChannelPricing{
		ChannelID: channelID, ModelKey: modelKey, Capability: "video", BillingMode: billingMode,
		PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 5,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: tierID, BillingMode: billingMode, UnitPriceMicrocredits: unitPrice,
			PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: costPrice},
		}},
	}
}

func seedChargeCredits(t *testing.T, store *gorm.DB, userID string, amount int64) {
	t.Helper()
	seedPoolCredits(t, store, userID, billingdto.CreditPoolVideo, amount)
}

func seedPoolCredits(t *testing.T, store *gorm.DB, userID string, pool billingdto.CreditPool, amount int64) {
	t.Helper()
	if _, err := billingrepository.NewStore(store).AddPoolAvailable(userID, pool, amount); err != nil {
		t.Fatalf("seed %s credits: %v", pool, err)
	}
}

func TestFixedRequestVideoChargesOnceForChannelAndUnified(t *testing.T) {
	cases := []struct {
		name      string
		policy    string
		build     func(store *gorm.DB) Pricing
		logicalID string
	}{
		{
			name: "channel", policy: "channel",
			build: func(store *gorm.DB) Pricing {
				source := videoChargeChannelPricing("chA", "v1", "tierA", billingdto.BillingModeFixedRequest, 8_000_000, 5_000_000)
				return NewPricing(store, PricingDeps{
					Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
					Users:   defaultPricingUsers(),
				})
			},
		},
		{
			name: "unified", policy: "unified", logicalID: "lm-video",
			build: func(store *gorm.DB) Pricing {
				source := videoChargeChannelPricing("chA", "v1", "tierA", billingdto.BillingModeFixedRequest, 8_000_000, 5_000_000)
				logical := unifiedLogicalModel("lm-video", billingdto.BillingModeFixedRequest, 8_000_000)
				return unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00v1": source},
					map[string]*pricevalue.LogicalModelPricing{"lm-video": logical}, defaultPricingUsers())
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := testdb.OpenTestDB(t)
			svc := tc.build(store)
			seedChargeCredits(t, store, "u1", 100_000_000)
			ctx := map[string]string{"videoSeconds": "5", "vquality": "720p", "size": "16:9"}
			quote, err := svc.QuoteModelPrice(QuoteRequest{
				UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
				LogicalModelID: tc.logicalID, PricePolicy: tc.policy, Quantity: 5, Context: ctx,
			})
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if quote.Quantity != 1 || quote.AmountMicrocredits != 8_000_000 || quote.ReservedHoldMicrocredits != 8_000_000 {
				t.Fatalf("fixed request video quote = %#v", quote)
			}
			order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
				UserID: "u1", IdempotencyKey: "fixed-video-" + tc.name, ModelKey: "v1", Capability: "video",
				ChannelID: "chA", PriceTierID: "tierA", LogicalModelID: tc.logicalID, PricePolicy: tc.policy,
				Quantity: 5, Context: ctx, TaskID: "task-" + tc.name,
			})
			if err != nil {
				t.Fatalf("reserve: %v", err)
			}
			if order.Quantity != 1 || order.AmountMicrocredits != 8_000_000 || order.ReservedAmountMicrocredits != 8_000_000 {
				t.Fatalf("fixed request video order = %#v", order)
			}
			if order.CostBillingMode != billingdto.BillingModeFixedRequest || order.CostQuantity != 1 || order.CostAmountMicrocredits != 5_000_000 {
				t.Fatalf("fixed request video cost = %#v", order.BillingCostSnapshot)
			}
			account := orderAccount(t, store, "u1")
			if account.VideoAvailableMicrocredits != 92_000_000 || account.VideoReservedMicrocredits != 8_000_000 {
				t.Fatalf("account after reserve = %#v", account)
			}
			if err := store.Transaction(func(tx *gorm.DB) error {
				return (SettlementSources{}).FinalizeTaskOutcomeInTx(tx, order.ID, billingdto.TaskSettlementOutcome{
					Status: billingdto.TaskOutcomeSucceeded,
					Evidence: billingdto.SettlementEvidence{
						Capability: "video", VideoSeconds: 5, Delivered: true,
					},
				})
			}); err != nil {
				t.Fatalf("finalize: %v", err)
			}
			stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
			if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 8_000_000 {
				t.Fatalf("settled fixed video order = %#v", stored)
			}
			if stored.CostQuantity != 1 || stored.CostAmountMicrocredits != 5_000_000 {
				t.Fatalf("settled fixed video cost = %#v", stored.BillingCostSnapshot)
			}
			account = orderAccount(t, store, "u1")
			if account.VideoAvailableMicrocredits != 92_000_000 || account.VideoReservedMicrocredits != 0 {
				t.Fatalf("account after settle = %#v", account)
			}
		})
	}
}

func TestPerSecondVideoSettlementIncludesReferenceVideoSeconds(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := videoChargeChannelPricing("chA", "v-ref", "tier-ref", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
	source.ReferenceVideoBilling = true
	tier := &source.Tiers[0]
	tier.ReferenceVideoUnitPriceMicrocredits = 3_000_000
	tier.CostPricing.ReferenceVideoUnitPriceMicrocredits = 500_000
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-ref": source}},
		Users:   defaultPricingUsers(),
	})
	seedChargeCredits(t, store, "u1", 100_000_000)
	ctx := map[string]string{"videoSeconds": "5", "vquality": "720p", "size": "16:9"}
	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "per-second-ref", ModelKey: "v-ref", Capability: "video",
		ChannelID: "chA", PriceTierID: "tier-ref", Quantity: 5, Context: ctx,
		ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-ref",
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.Quantity != 8 || order.AmountMicrocredits != 24_000_000 || order.ReservedAmountMicrocredits != 24_000_000 {
		t.Fatalf("per-second order = %#v", order)
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		return (SettlementSources{}).FinalizeTaskOutcomeInTx(tx, order.ID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{
				Capability: "video", VideoSeconds: 5, ReferenceVideoSeconds: 3, Delivered: true,
			},
		})
	}); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusSettled || stored.Quantity != 8 || stored.ActualAmountMicrocredits != 24_000_000 {
		t.Fatalf("settled per-second reference order = %#v", stored)
	}
	if stored.CostBillingMode != billingdto.BillingModePerSecond || stored.CostQuantity != 8 || stored.CostAmountMicrocredits != 4_000_000 {
		t.Fatalf("per-second independent cost snapshot = %#v", stored.BillingCostSnapshot)
	}
	account := orderAccount(t, store, "u1")
	if account.VideoAvailableMicrocredits != 76_000_000 || account.VideoReservedMicrocredits != 0 {
		t.Fatalf("account after settle = %#v", account)
	}
}

func TestUserFixedRequestPriceIndependentFromTokenCost(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := unifiedPricingFixture("chA", "v1", "tierA", 8_000_000, 5_000_000, billingdto.BillingModeToken)
	tier := &source.Tiers[0]
	tier.UnitPriceMicrocredits = 0
	tier.OutputTokenPriceMicrocredits = 200_000
	tier.CostPricing = pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 33_333_333}
	source.Capability = "video"
	logical := unifiedLogicalModel("lm-video-cost-token", billingdto.BillingModeFixedRequest, 10_000_000)
	svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00v1": source},
		map[string]*pricevalue.LogicalModelPricing{"lm-video-cost-token": logical}, defaultPricingUsers())
	seedChargeCredits(t, store, "u1", 100_000_000)
	ctx := map[string]string{"videoSeconds": "5", "vquality": "720p", "size": "16:9"}
	quote, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
		LogicalModelID: "lm-video-cost-token", PricePolicy: "unified", Quantity: 5, Context: ctx,
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// 用户按次 10 积分；成本按供应商 Token：5s 720p 16:9 = 108000 tokens × 33.333333 积分/百万 ≈ 3.6 积分。
	if quote.Quantity != 1 || quote.BusinessQuantity != 5 || quote.AmountMicrocredits != 10_000_000 {
		t.Fatalf("user fixed price quote = %#v", quote)
	}
	if quote.CostBillingMode != billingdto.BillingModeToken || quote.CostQuantity != 108_000 || quote.CostAmountMicrocredits != 3_600_000 {
		t.Fatalf("independent token cost quote = mode=%s qty=%d amount=%d", quote.CostBillingMode, quote.CostQuantity, quote.CostAmountMicrocredits)
	}
	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "fixed-user-token-cost", ModelKey: "v1", Capability: "video",
		ChannelID: "chA", PriceTierID: "tierA", LogicalModelID: "lm-video-cost-token", PricePolicy: "unified",
		Quantity: 5, Context: ctx, TaskID: "task-cost-independent",
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.AmountMicrocredits != 10_000_000 || order.CostBillingMode != billingdto.BillingModeToken ||
		order.CostQuantity != 108_000 || order.CostAmountMicrocredits != 3_600_000 {
		t.Fatalf("order user/cost separation = %#v snapshot=%#v", order, order.BillingCostSnapshot)
	}
}

func TestTokenAndImageCostUseIndependentUnits(t *testing.T) {
	t.Run("token_input_output_cache", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := &billingdto.ChannelPricing{
			ChannelID: "chA", ModelKey: "tm", Capability: "text", BillingMode: billingdto.BillingModeToken,
			PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 1,
			Tiers: []billingdto.ChannelPriceTier{{
				ID: "tier-token", BillingMode: billingdto.BillingModeToken, PriceConfigured: true, Enabled: true,
				InputTokenPriceMicrocredits: 2_000_000, OutputTokenPriceMicrocredits: 8_000_000,
				CachedTokenPriceMicrocredits: 1_000_000, CacheWriteTokenPriceMicrocredits: 1_500_000,
				CostPricing: pricevalue.CreditCostPricing{
					Configured: true, InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 4_000_000,
					CachedTokenPriceMicrocredits: 500_000, CacheWriteTokenPriceMicrocredits: 750_000,
				},
			}},
		}
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00tm": source}},
			Users:   defaultPricingUsers(),
		})
		seedPoolCredits(t, store, "u1", billingdto.CreditPoolGeneral, 100_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "token-cache", ModelKey: "tm", Capability: "text",
			ChannelID: "chA", PriceTierID: "tier-token", Quantity: 1_000_000,
			Context: map[string]string{"estimatedInputTokens": "1000000"}, TaskID: "task-token-cache",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if order.InputTokenPriceMicrocredits != 2_000_000 || order.CachedTokenPriceMicrocredits != 1_000_000 ||
			order.CostPricing.InputTokenPriceMicrocredits != 1_000_000 || order.CostPricing.CachedTokenPriceMicrocredits != 500_000 {
			t.Fatalf("token price snapshot = %#v cost=%#v", order, order.CostPricing)
		}
		usage := &billingdto.SettlementTokenUsage{
			InputTokens: 1_000_000, OutputTokens: 500_000, CachedTokens: 200_000, CacheWriteTokens: 100_000, Available: true,
		}
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{Capability: "text", TokenUsage: usage, Delivered: true},
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		// 普通输入 700k×2 + 缓存 200k×1 + 缓存写 100k×1.5 + 输出 500k×8 = 5.75 积分（每百万单位）。
		if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 5_750_000 {
			t.Fatalf("settled token order = %#v", stored)
		}
		// 成本：700k×1 + 200k×0.5 + 100k×0.75 + 500k×4 = 2.875 积分；成本数量为输入+输出总 Token。
		if stored.CostBillingMode != billingdto.BillingModeToken || stored.CostQuantity != 1_500_000 || stored.CostAmountMicrocredits != 2_875_000 {
			t.Fatalf("token cost snapshot = %#v", stored.BillingCostSnapshot)
		}
		if stored.Quantity != 500_000 || stored.InputTokens != 1_000_000 || stored.OutputTokens != 500_000 ||
			stored.CachedTokens != 200_000 || stored.CacheWriteTokens != 100_000 {
			t.Fatalf("token usage evidence = %#v", stored)
		}
	})

	t.Run("image_pixels", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		salePricing := &pricevalue.ImagePricing{
			InputPriceMicrocredits: 500_000, FreeInputImages: 0,
			OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 1_000_000, UnitPriceMicrocredits: 2_000_000}, {MaxPixels: 0, UnitPriceMicrocredits: 4_000_000}},
		}
		costPricing := &pricevalue.ImagePricing{
			InputPriceMicrocredits: 200_000, FreeInputImages: 0,
			OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 1_000_000, UnitPriceMicrocredits: 1_000_000}, {MaxPixels: 0, UnitPriceMicrocredits: 2_500_000}},
		}
		source := &billingdto.ChannelPricing{
			ChannelID: "chA", ModelKey: "img", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
			PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 1,
			Tiers: []billingdto.ChannelPriceTier{{
				ID: "tier-image", BillingMode: billingdto.BillingModeImageUsage, PriceConfigured: true, Enabled: true,
				ImagePricing: salePricing,
				CostPricing:  pricevalue.CreditCostPricing{Configured: true, ImagePricing: costPricing},
			}},
		}
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00img": source}},
			Users:   defaultPricingUsers(),
		})
		seedPoolCredits(t, store, "u1", billingdto.CreditPoolImage, 20_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "image-cost-pixels", ModelKey: "img", Capability: "image",
			ChannelID: "chA", PriceTierID: "tier-image", Quantity: 2, ImageInputs: 1, ImageOutputs: 2, TaskID: "task-image-cost",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		// 预占成本按最高像素档：输入 0.2 + 2×2.5 = 5.2 积分。
		if order.CostBillingMode != billingdto.BillingModeImageUsage || order.CostQuantity != 2 || order.CostAmountMicrocredits != 5_200_000 {
			t.Fatalf("image reserve cost = %#v", order.BillingCostSnapshot)
		}
		usage := &billingdto.ImageBillingUsage{
			InputImages: 1,
			Outputs: []billingdto.ImageOutputUsage{
				{Index: 0, Width: 512, Height: 512},
				{Index: 1, Width: 1024, Height: 1024},
			},
			Source: "provider",
		}
		usageRaw, _ := json.Marshal(usage)
		order.ImageUsageJSON = string(usageRaw)
		if err := store.Model(&billingmodel.BillingOrder{}).Where("id = ?", order.ID).Update("image_usage_json", string(usageRaw)).Error; err != nil {
			t.Fatal(err)
		}
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{Capability: "image", ImageUsage: usage, Delivered: true},
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		// 售价：输入 0.5 + 512²(2) + 1024²(4) = 6.5 积分；成本：输入 0.2 + 512²(1) + 1024²(2.5) = 3.7 积分。
		if stored.Status != billingdto.BillingStatusSettled || stored.Quantity != 2 || stored.ActualAmountMicrocredits != 6_500_000 {
			t.Fatalf("settled image order = %#v", stored)
		}
		if stored.CostQuantity != 2 || stored.CostAmountMicrocredits != 3_700_000 {
			t.Fatalf("image pixel cost snapshot = %#v", stored.BillingCostSnapshot)
		}
	})
}

func TestVideoTokenHoldBufferAndCost(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := videoChargeChannelPricing("chA", "v-token", "tier-token", billingdto.BillingModeToken, 0, 0)
	tier := &source.Tiers[0]
	tier.OutputTokenPriceMicrocredits = 200_000
	tier.CostPricing = pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 33_333_333}
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-token": source}},
		Users:   defaultPricingUsers(),
	})
	quote, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "v-token", ChannelID: "chA", PriceTierID: "tier-token",
		Quantity: 5, Context: map[string]string{"videoSeconds": "5", "vquality": "720p", "size": "16:9"},
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// 视频 Token：5s 720p 16:9 公式 108000 Token，预占额外 10% 缓冲 = 118800 Token。
	if quote.VideoFormulaTokens != 108_000 || quote.VideoReservedTokens != 118_800 {
		t.Fatalf("video token estimate = formula=%d reserved=%d", quote.VideoFormulaTokens, quote.VideoReservedTokens)
	}
	if quote.Quantity != 108_000 || quote.BusinessQuantity != 5 || quote.AmountMicrocredits != 21_600 || quote.ReservedHoldMicrocredits != 23_760 {
		t.Fatalf("video token quote amounts = %#v", quote)
	}
	if quote.CostBillingMode != billingdto.BillingModeToken || quote.CostQuantity != 108_000 || quote.CostAmountMicrocredits != 3_600_000 {
		t.Fatalf("video token cost quote = %#v", quote.CostPricing)
	}
}

func TestUnifiedAcceptsCostOnlyRouteWhileChannelRequiresSalePrice(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := unifiedPricingFixture("chA", "v1", "tierA", 8_000_000, 5_000_000, billingdto.BillingModeFixedRequest)
	source.Capability = "video"
	source.Tiers[0].PriceConfigured = false
	logical := unifiedLogicalModel("lm-cost-only", billingdto.BillingModeFixedRequest, 10_000_000)
	svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00v1": source},
		map[string]*pricevalue.LogicalModelPricing{"lm-cost-only": logical}, defaultPricingUsers())
	seedChargeCredits(t, store, "u1", 100_000_000)
	quote, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
		LogicalModelID: "lm-cost-only", PricePolicy: "unified", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
	})
	if err != nil {
		t.Fatalf("unified cost-only route quote: %v", err)
	}
	if quote.Quantity != 1 || quote.AmountMicrocredits != 10_000_000 || !quote.CostPricing.Configured || quote.CostAmountMicrocredits != 5_000_000 {
		t.Fatalf("unified cost-only quote = %#v cost=%#v", quote, quote.CostPricing)
	}
	if _, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
		Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
	}); !errors.Is(err, ErrModelPriceNotConfigured) {
		t.Fatalf("channel quote without sale price must fail, got %v", err)
	}
}

func TestChannelQuoteAllowsUnconfiguredCostAndRejectsIncompleteCost(t *testing.T) {
	t.Run("cost_not_configured_allowed_with_zero_cost", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v1", "tierA", billingdto.BillingModeFixedRequest, 8_000_000, 5_000_000)
		source.Tiers[0].CostPricing = pricevalue.CreditCostPricing{}
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
			Users:   defaultPricingUsers(),
		})
		seedChargeCredits(t, store, "u1", 100_000_000)
		quote, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
			Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
		})
		if err != nil {
			t.Fatalf("channel quote without configured cost should succeed, got %v", err)
		}
		if quote.AmountMicrocredits != 8_000_000 || quote.CostPricing.Configured || quote.CostAmountMicrocredits != 0 || quote.CostQuantity != 0 {
			t.Fatalf("unexpected quote = %#v cost=%#v", quote, quote.CostPricing)
		}
	})
	t.Run("cost_configured_without_price_rejected", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v1", "tierA", billingdto.BillingModeFixedRequest, 8_000_000, 5_000_000)
		source.Tiers[0].CostPricing = pricevalue.CreditCostPricing{Configured: true}
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
			Users:   defaultPricingUsers(),
		})
		seedChargeCredits(t, store, "u1", 100_000_000)
		_, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
			Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
		})
		if !errors.Is(err, ErrModelPriceNotConfigured) {
			t.Fatalf("incomplete configured cost err = %v, want ErrModelPriceNotConfigured", err)
		}
	})
}

func TestImageSettlementOverAuthorizationAndMissingEvidenceMarksUncertain(t *testing.T) {
	pricing := &pricevalue.ImagePricing{
		InputPriceMicrocredits: 0, FreeInputImages: 0,
		OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 1_000_000, UnitPriceMicrocredits: 2_000_000}},
	}
	pricingRaw, _ := json.Marshal(pricing)
	usage := &billingdto.ImageBillingUsage{
		InputImages: 0,
		Outputs: []billingdto.ImageOutputUsage{
			{Index: 0, Width: 512, Height: 512},
			{Index: 1, Width: 512, Height: 512},
			{Index: 2, Width: 512, Height: 512},
		},
		Source: "provider",
	}
	t.Run("over_max_outputs", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u1", IdempotencyKey: "img-over-outputs", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
			ReservedAmountMicrocredits: 10_000_000, AmountMicrocredits: 10_000_000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 10_000_000,
			ImagePricingJSON: string(pricingRaw), ImageMaxOutputImages: 2, RequestHash: "img-over-outputs",
		}, 20_000_000)
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{Capability: "image", ImageUsage: usage, Delivered: true},
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusUncertain || !strings.Contains(stored.ErrorText, "上限") {
			t.Fatalf("over output image order = %#v", stored)
		}
	})
	t.Run("over_charge_limit", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u1", IdempotencyKey: "img-over-limit", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
			ReservedAmountMicrocredits: 10_000_000, AmountMicrocredits: 10_000_000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 4_000_000,
			ImagePricingJSON: string(pricingRaw), ImageMaxOutputImages: 3, RequestHash: "img-over-limit",
		}, 20_000_000)
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{Capability: "image", ImageUsage: usage, Delivered: true},
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusUncertain || !strings.Contains(stored.ErrorText, "授权上限") {
			t.Fatalf("over limit image order = %#v", stored)
		}
	})
	t.Run("missing_usage", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u1", IdempotencyKey: "img-missing-usage", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
			ReservedAmountMicrocredits: 10_000_000, AmountMicrocredits: 10_000_000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 10_000_000,
			ImagePricingJSON: string(pricingRaw), ImageMaxOutputImages: 1, RequestHash: "img-missing-usage",
		}, 20_000_000)
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeSucceeded, Evidence: billingdto.SettlementEvidence{Capability: "image", Delivered: true},
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusUncertain || !strings.Contains(stored.ErrorText, "图片实际用量") {
			t.Fatalf("missing image usage order = %#v", stored)
		}
	})
}

func TestSettlementAboveChargeLimitMarksUncertain(t *testing.T) {
	t.Run("per_second_video", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		source := videoChargeChannelPricing("chA", "v1", "tierA", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
			Users:   defaultPricingUsers(),
		})
		seedChargeCredits(t, store, "u1", 100_000_000)
		order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
			UserID: "u1", IdempotencyKey: "limit-per-second", ModelKey: "v1", Capability: "video",
			ChannelID: "chA", PriceTierID: "tierA", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
			TaskID: "task-limit-ps",
		})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if order.ChargeLimitMicrocredits != 10_000_000 || order.ReservedAmountMicrocredits != 10_000_000 {
			t.Fatalf("order snapshot = %#v", order)
		}
		if err := store.Transaction(func(tx *gorm.DB) error {
			return (SettlementSources{}).FinalizeTaskOutcomeInTx(tx, order.ID, billingdto.TaskSettlementOutcome{
				Status: billingdto.TaskOutcomeSucceeded,
				Evidence: billingdto.SettlementEvidence{
					Capability: "video", VideoSeconds: 8, Delivered: true,
				},
			})
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusUncertain || stored.ErrorText == "" {
			t.Fatalf("over-limit per-second order must be uncertain: %#v", stored)
		}
		// MED-03：超上限转 uncertain 必须持久化未截断金额与真实用量。
		if stored.UncappedAmountMicrocredits != 16_000_000 || stored.Quantity != 8 {
			t.Fatalf("over-limit per-second order must persist uncapped amount & qty: %#v", stored)
		}
		account := orderAccount(t, store, "u1")
		if account.VideoAvailableMicrocredits != 90_000_000 || account.VideoReservedMicrocredits != 10_000_000 {
			t.Fatalf("over-limit account = %#v", account)
		}
	})

	t.Run("token", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		order := seedBillingOrder(t, store, billingdto.BillingOrder{
			UserID: "u1", IdempotencyKey: "limit-token", Capability: "text", BillingMode: billingdto.BillingModeToken,
			ReservedAmountMicrocredits: 1_000_000, AmountMicrocredits: 1_000_000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 1_000_000,
			OutputTokenPriceMicrocredits: 1_000_000, RequestHash: "limit-token",
		}, 2_000_000)
		if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{
				Capability: "text",
				TokenUsage: &billingdto.SettlementTokenUsage{OutputTokens: 3_000_000, Available: true},
				Delivered:  true,
			},
		}); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
		if stored.Status != billingdto.BillingStatusUncertain || stored.ErrorText == "" {
			t.Fatalf("over-limit token order must be uncertain: %#v", stored)
		}
		// MED-03：Token 超授权上限转 uncertain 必须持久化 uncapped_amount_microcredits 与真实 Token 用量快照。
		if stored.UncappedAmountMicrocredits != 3_000_000 || stored.OutputTokens != 3_000_000 || !stored.UsageAvailable {
			t.Fatalf("over-limit token order must persist uncapped amount & token snapshot: %#v", stored)
		}
		account := orderAccount(t, store, "u1")
		if account.AvailableMicrocredits != 1_000_000 || account.ReservedMicrocredits != 1_000_000 {
			t.Fatalf("over-limit token account = %#v", account)
		}
	})
}

func TestFixedRequestImageChargesRequestCountForChannelAndUnified(t *testing.T) {
	cases := []struct {
		name      string
		policy    string
		build     func(store *gorm.DB) Pricing
		logicalID string
	}{
		{
			name: "channel", policy: "channel",
			build: func(store *gorm.DB) Pricing {
				source := videoChargeChannelPricing("chA", "img-v1", "tierImg", billingdto.BillingModeFixedRequest, 8_000_000, 5_000_000)
				source.Capability = "image"
				return NewPricing(store, PricingDeps{
					Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00img-v1": source}},
					Users:   defaultPricingUsers(),
				})
			},
		},
		{
			name: "unified", policy: "unified", logicalID: "lm-image",
			build: func(store *gorm.DB) Pricing {
				source := videoChargeChannelPricing("chA", "img-v1", "tierImg", billingdto.BillingModeFixedRequest, 8_000_000, 5_000_000)
				source.Capability = "image"
				logical := unifiedLogicalModel("lm-image", billingdto.BillingModeFixedRequest, 8_000_000)
				return unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00img-v1": source},
					map[string]*pricevalue.LogicalModelPricing{"lm-image": logical}, defaultPricingUsers())
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := testdb.OpenTestDB(t)
			svc := tc.build(store)
			seedPoolCredits(t, store, "u1", billingdto.CreditPoolImage, 100_000_000)
			quote, err := svc.QuoteModelPrice(QuoteRequest{
				UserID: "u1", ModelKey: "img-v1", ChannelID: "chA", PriceTierID: "tierImg",
				LogicalModelID: tc.logicalID, PricePolicy: tc.policy, Quantity: 4,
				Context: map[string]string{"count": "4", "size": "1024x1024"},
			})
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if quote.Quantity != 4 || quote.BusinessQuantity != 4 || quote.AmountMicrocredits != 32_000_000 || quote.ReservedHoldMicrocredits != 32_000_000 {
				t.Fatalf("fixed request image quote = %#v", quote)
			}
			order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
				UserID: "u1", IdempotencyKey: "fixed-image-" + tc.name, ModelKey: "img-v1", Capability: "image",
				ChannelID: "chA", PriceTierID: "tierImg", LogicalModelID: tc.logicalID, PricePolicy: tc.policy,
				Quantity: 4, Context: map[string]string{"count": "4", "size": "1024x1024"}, TaskID: "task-image-" + tc.name,
			})
			if err != nil {
				t.Fatalf("reserve: %v", err)
			}
			if order.Quantity != 4 || order.AmountMicrocredits != 32_000_000 || order.ReservedAmountMicrocredits != 32_000_000 {
				t.Fatalf("fixed request image order = %#v", order)
			}
			// MED-04：图片 fixed_request 成本按实际计费用量（4 张 × 5 积分 = 20 积分）而非硬编码 1。
			if order.CostBillingMode != billingdto.BillingModeFixedRequest || order.CostQuantity != 4 || order.CostAmountMicrocredits != 20_000_000 {
				t.Fatalf("fixed request image cost = %#v", order.BillingCostSnapshot)
			}
			account := orderAccount(t, store, "u1")
			if account.ImageAvailableMicrocredits != 68_000_000 || account.ImageReservedMicrocredits != 32_000_000 {
				t.Fatalf("account after reserve = %#v", account)
			}
			if err := finalizeOutcome(t, store, order.ID, billingdto.TaskSettlementOutcome{
				Status:   billingdto.TaskOutcomeSucceeded,
				Evidence: billingdto.SettlementEvidence{Capability: "image", Delivered: true},
			}); err != nil {
				t.Fatalf("finalize: %v", err)
			}
			stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
			if stored.Status != billingdto.BillingStatusSettled || stored.Quantity != 4 || stored.ActualAmountMicrocredits != 32_000_000 {
				t.Fatalf("settled fixed image order = %#v", stored)
			}
			if stored.CostQuantity != 4 || stored.CostAmountMicrocredits != 20_000_000 {
				t.Fatalf("settled fixed image cost = %#v", stored.BillingCostSnapshot)
			}
			account = orderAccount(t, store, "u1")
			if account.ImageAvailableMicrocredits != 68_000_000 || account.ImageReservedMicrocredits != 0 {
				t.Fatalf("account after settle = %#v", account)
			}
		})
	}
}
