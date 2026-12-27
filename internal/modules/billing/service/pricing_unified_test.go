package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	pricevalue "mfncanvas/internal/shared/pricing"
)

type fakeLogicalPricingCatalog struct {
	items map[string]*pricevalue.LogicalModelPricing
	err   error
}

func (f fakeLogicalPricingCatalog) LoadLogicalModelPricing(_ *gorm.DB, id string) (*pricevalue.LogicalModelPricing, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.items[id], nil
}

func unifiedPricingFixture(channelID, modelKey, tierID string, sale, cost int64, billingMode string) *billingdto.ChannelPricing {
	return &billingdto.ChannelPricing{
		ChannelID: channelID, ModelKey: modelKey, Capability: "text", BillingMode: billingMode,
		PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 7,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: tierID, BillingMode: billingMode, UnitPriceMicrocredits: sale, PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: cost},
		}},
	}
}

func unifiedLogicalModel(id string, billingMode string, unitPrice int64) *pricevalue.LogicalModelPricing {
	return &pricevalue.LogicalModelPricing{
		ID: id, Code: "unified-model", RevisionID: "rev-1", RevisionVersion: 2,
		PricePolicy: "unified", BillingMode: billingMode, PriceCurrency: billingdto.PriceCurrencyCredits,
		UnitPriceMicrocredits: unitPrice,
	}
}

func unifiedPricingService(store *gorm.DB, channels map[string]*billingdto.ChannelPricing, logical map[string]*pricevalue.LogicalModelPricing, users fakeUserPricing) Pricing {
	return NewPricing(store, PricingDeps{
		Catalog:        fakePricingCatalog{items: channels},
		LogicalCatalog: fakeLogicalPricingCatalog{items: logical},
		Users:          users,
	})
}

func TestQuoteUnifiedUsesLogicalPriceAndRouteCost(t *testing.T) {
	store := testdb.OpenTestDB(t)
	channels := map[string]*billingdto.ChannelPricing{
		"chA\x00mA": unifiedPricingFixture("chA", "mA", "tierA", 8_000_000, 5_000_000, billingdto.BillingModeFixedRequest),
		"chB\x00mB": unifiedPricingFixture("chB", "mB", "tierB", 12_000_000, 7_000_000, billingdto.BillingModeFixedRequest),
	}
	logical := map[string]*pricevalue.LogicalModelPricing{"lm1": unifiedLogicalModel("lm1", billingdto.BillingModeFixedRequest, 10_000_000)}
	svc := unifiedPricingService(store, channels, logical, defaultPricingUsers())
	quoteA, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "mA", ChannelID: "chA", PriceTierID: "tierA",
		LogicalModelID: "lm1", PricePolicy: "unified", Quantity: 1,
	})
	if err != nil {
		t.Fatalf("quote A: %v", err)
	}
	if quoteA.AmountMicrocredits != 10_000_000 || quoteA.PriceVersion != 2 || quoteA.TierID != "lm1" || quoteA.PricePolicy != "unified" {
		t.Fatalf("quote A = %#v", quoteA)
	}
	if !quoteA.CostPricing.Configured || quoteA.CostPricing.UnitPriceMicrocredits != 5_000_000 {
		t.Fatalf("cost A = %#v", quoteA.CostPricing)
	}
	quoteB, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "mB", ChannelID: "chB", PriceTierID: "tierB",
		LogicalModelID: "lm1", PricePolicy: "unified", Quantity: 1,
	})
	if err != nil {
		t.Fatalf("quote B: %v", err)
	}
	if quoteB.AmountMicrocredits != 10_000_000 || quoteB.CostPricing.UnitPriceMicrocredits != 7_000_000 {
		t.Fatalf("quote B = %#v cost=%#v", quoteB, quoteB.CostPricing)
	}
}

func TestQuoteUnifiedPerSecondReferenceVideoAndGroupMultiplier(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := unifiedPricingFixture("chA", "mA", "tierA", 8_000_000, 5_000_000, billingdto.BillingModePerSecond)
	source.Capability = "video"
	source.ReferenceVideoBilling = true
	tier := &source.Tiers[0]
	tier.ReferenceVideoUnitPriceMicrocredits = 3_000_000
	tier.CostPricing.ReferenceVideoUnitPriceMicrocredits = 2_000_000
	logical := unifiedLogicalModel("lm-video", billingdto.BillingModePerSecond, 2_000_000)
	logical.ReferenceVideoBilling = true
	logical.ReferenceVideoUnitPriceMicrocredits = 3_000_000
	groups := fakeUserPricing{effective: "vip", groups: map[string]billingdto.UserGroupPricing{
		"vip": {Code: "vip", RatioBasisPoints: 15000, PointsPerUSDMicrocredits: 7_000_000, PointsPerCNYMicrocredits: 1_000_000},
	}}
	svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00mA": source}, map[string]*pricevalue.LogicalModelPricing{"lm-video": logical}, groups)
	quote, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "mA", ChannelID: "chA", PriceTierID: "tierA",
		LogicalModelID: "lm-video", PricePolicy: "unified", Quantity: 5,
		ReferenceVideoCount: 1, ReferenceVideoSeconds: 3,
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// 参考视频计费：8 秒(5+3) * 3 积分 * 1.5 倍率 = 36 积分。
	if quote.Quantity != 8 || quote.AmountMicrocredits != 36_000_000 || quote.ReservedHoldMicrocredits != 36_000_000 || !quote.ReferenceVideoBilled {
		t.Fatalf("quote = %#v", quote)
	}
	if quote.CostPricing.UnitPriceMicrocredits != 5_000_000 || quote.CostPricing.ReferenceVideoUnitPriceMicrocredits != 2_000_000 || quote.CostBillingMode != billingdto.BillingModePerSecond {
		t.Fatalf("cost snapshot = %#v mode=%s", quote.CostPricing, quote.CostBillingMode)
	}
	if quote.MultiplierBPS != 15000 {
		t.Fatalf("multiplier = %d", quote.MultiplierBPS)
	}
}

func TestQuoteUnifiedTokenVideoFormulaReferenceAndReserved(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	source := unifiedPricingFixture("chA", "v1", "tierA", 8_000_000, 5_000_000, billingdto.BillingModeToken)
	source.Capability = "video"
	source.ReferenceVideoBilling = true
	tier := &source.Tiers[0]
	tier.OutputTokenPriceMicrocredits = 200_000
	tier.ReferenceVideoOutputTokenPriceMicrocredits = 300_000
	tier.CostPricing = pricevalue.CreditCostPricing{
		Configured: true, OutputTokenPriceMicrocredits: 100_000, ReferenceVideoOutputTokenPriceMicrocredits: 150_000,
	}
	logical := unifiedLogicalModel("lm-token", billingdto.BillingModeToken, 0)
	logical.OutputTokenPriceMicrocredits = 200_000
	logical.ReferenceVideoBilling = true
	logical.ReferenceVideoOutputTokenPriceMicrocredits = 300_000
	svc := NewPricing(store, PricingDeps{
		Catalog:        fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
		LogicalCatalog: fakeLogicalPricingCatalog{items: map[string]*pricevalue.LogicalModelPricing{"lm-token": logical}},
		Users:          defaultPricingUsers(),
		Now:            func() time.Time { return now },
	})
	quote, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
		LogicalModelID: "lm-token", PricePolicy: "unified", Quantity: 5,
		ReferenceVideoCount: 1, ReferenceVideoSeconds: 3,
		Context: map[string]string{"vquality": "720p", "size": "16:9"},
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	if quote.BillingMode != billingdto.BillingModeToken || quote.VideoFormulaTokens <= 108_000 || quote.VideoReservedTokens <= quote.VideoFormulaTokens {
		t.Fatalf("video token estimate = %#v formula=%d reserved=%d", quote, quote.VideoFormulaTokens, quote.VideoReservedTokens)
	}
	if quote.AmountMicrocredits <= 0 || quote.ReservedHoldMicrocredits <= quote.AmountMicrocredits {
		t.Fatalf("amount/reserved = %d/%d", quote.AmountMicrocredits, quote.ReservedHoldMicrocredits)
	}
	if quote.ReferenceVideoBilled != true || quote.OutputTokenPriceMicrocredits != 300_000 ||
		quote.CostPricing.OutputTokenPriceMicrocredits != 100_000 || quote.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits != 150_000 {
		t.Fatalf("reference token snapshot = %#v cost=%#v", quote, quote.CostPricing)
	}
	if quote.CostBillingMode != billingdto.BillingModeToken {
		t.Fatalf("cost mode = %s", quote.CostBillingMode)
	}
}

func TestQuoteUnifiedImageUsageCapsOutputs(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := &billingdto.ChannelPricing{
		ChannelID: "chA", ModelKey: "img", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		PriceCurrency: billingdto.PriceCurrencyCredits, ImageMaxOutputs: 1,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: "tier-img", BillingMode: billingdto.BillingModeImageUsage, PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{
				Configured: true,
				ImagePricing: &pricevalue.ImagePricing{
					InputPriceMicrocredits: 50, FreeInputImages: 0,
					OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 10_000, UnitPriceMicrocredits: 200}},
				},
			},
		}},
	}
	logical := unifiedLogicalModel("lm-img", billingdto.BillingModeImageUsage, 0)
	logical.ImagePricing = &pricevalue.ImagePricing{InputPriceMicrocredits: 100, FreeInputImages: 0, OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 10_000, UnitPriceMicrocredits: 500}}}
	svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00img": source}, map[string]*pricevalue.LogicalModelPricing{"lm-img": logical}, defaultPricingUsers())
	quote, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "img", ChannelID: "chA", PriceTierID: "tier-img",
		LogicalModelID: "lm-img", PricePolicy: "unified", Quantity: 3, ImageInputs: 1, ImageOutputs: 3,
	})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// 1 张输入 100 + 1 张最高输出 500 = 600 微积分，输出张数按渠道上限截断为 1。
	if quote.Quantity != 1 || quote.ImageInputImages != 1 || quote.ImageMaxOutputImages != 1 || quote.AmountMicrocredits != 600 {
		t.Fatalf("quote = %#v", quote)
	}
	if quote.ImagePricing == nil || quote.ImagePricing.OutputTiers[0].UnitPriceMicrocredits != 500 || !quote.CostPricing.Configured {
		t.Fatalf("image pricing=%#v cost=%#v", quote.ImagePricing, quote.CostPricing)
	}
}

func TestQuoteUnifiedRejectsMissingCostOrMismatchedPolicy(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := unifiedPricingFixture("chA", "mA", "tierA", 8_000_000, 5_000_000, billingdto.BillingModeFixedRequest)
	source.Tiers[0].CostPricing.Configured = false
	logical := unifiedLogicalModel("lm1", billingdto.BillingModeFixedRequest, 10_000_000)
	svc := unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00mA": source}, map[string]*pricevalue.LogicalModelPricing{"lm1": logical}, defaultPricingUsers())
	if _, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "mA", ChannelID: "chA", PriceTierID: "tierA",
		LogicalModelID: "lm1", PricePolicy: "unified", Quantity: 1,
	}); !errors.Is(err, ErrModelPriceNotConfigured) {
		t.Fatalf("missing cost err = %v", err)
	}
	source.Tiers[0].CostPricing.Configured = true
	logical.PricePolicy = "channel"
	svc = unifiedPricingService(store, map[string]*billingdto.ChannelPricing{"chA\x00mA": source}, map[string]*pricevalue.LogicalModelPricing{"lm1": logical}, defaultPricingUsers())
	if _, err := svc.QuoteModelPrice(QuoteRequest{
		UserID: "u1", ModelKey: "mA", ChannelID: "chA", PriceTierID: "tierA",
		LogicalModelID: "lm1", PricePolicy: "unified", Quantity: 1,
	}); !errors.Is(err, ErrModelPriceNotConfigured) {
		t.Fatalf("policy mismatch err = %v", err)
	}
}

func TestReserveUnifiedBillingOrderStoresUserPriceAndIndependentCost(t *testing.T) {
	store := testdb.OpenTestDB(t)
	channels := map[string]*billingdto.ChannelPricing{
		"chA\x00mA": unifiedPricingFixture("chA", "mA", "tierA", 8_000_000, 5_000_000, billingdto.BillingModeFixedRequest),
	}
	logical := map[string]*pricevalue.LogicalModelPricing{"lm1": unifiedLogicalModel("lm1", billingdto.BillingModeFixedRequest, 10_000_000)}
	svc := unifiedPricingService(store, channels, logical, defaultPricingUsers())
	if _, err := billingrepository.NewStore(store).AddPoolAvailable("u1", billingdto.CreditPoolGeneral, 50_000_000); err != nil {
		t.Fatal(err)
	}
	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "unified-1", ModelKey: "mA", Capability: "text",
		ChannelID: "chA", LogicalModelID: "lm1", PricePolicy: "unified", PriceTierID: "tierA", Quantity: 1,
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.PricePolicy != "unified" || order.TierID != "lm1" || order.PriceVersion != 2 || order.ChannelID != "chA" {
		t.Fatalf("order identity = %#v", order)
	}
	if order.AmountMicrocredits != 10_000_000 || order.ReservedAmountMicrocredits != 10_000_000 || order.UnitPriceMicrocredits != 10_000_000 {
		t.Fatalf("user snapshot = %#v", order)
	}
	if !order.CostPricing.Configured || order.CostPricing.UnitPriceMicrocredits != 5_000_000 || order.CostBillingMode != billingdto.BillingModeFixedRequest {
		t.Fatalf("cost snapshot = %#v mode=%s", order.CostPricing, order.CostBillingMode)
	}
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if err != nil || account.AvailableMicrocredits != 40_000_000 || account.ReservedMicrocredits != 10_000_000 {
		t.Fatalf("account = %#v err=%v", account, err)
	}
	// 固定按次结算按订单预授权金额收敛，供应商成本快照保持不变。
	if err := store.Transaction(func(tx *gorm.DB) error {
		return SettlementSources{}.FinalizeTaskOutcomeInTx(tx, order.ID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeSucceeded, Evidence: billingdto.SettlementEvidence{Delivered: true},
		})
	}); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	stored, err := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 10_000_000 || stored.CostPricing.UnitPriceMicrocredits != 5_000_000 {
		t.Fatalf("settled order = %#v", stored)
	}
	account, _ = billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if account.AvailableMicrocredits != 40_000_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("account after settle = %#v", account)
	}
}

func TestVideoTokenPricingRejectsZeroAmount(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)

	t.Run("unified_video_token_zero_output_price_with_input_price", func(t *testing.T) {
		source := unifiedPricingFixture("chA", "v1", "tierA", 0, 0, billingdto.BillingModeToken)
		source.Capability = "video"
		source.Tiers[0].CostPricing = pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 100_000}
		logical := unifiedLogicalModel("lm-zero-out", billingdto.BillingModeToken, 0)
		logical.InputTokenPriceMicrocredits = 500_000
		logical.OutputTokenPriceMicrocredits = 0
		svc := NewPricing(store, PricingDeps{
			Catalog:        fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
			LogicalCatalog: fakeLogicalPricingCatalog{items: map[string]*pricevalue.LogicalModelPricing{"lm-zero-out": logical}},
			Users:          defaultPricingUsers(),
			Now:            func() time.Time { return now },
		})
		if _, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
			LogicalModelID: "lm-zero-out", PricePolicy: "unified", Quantity: 5,
			Context: map[string]string{"vquality": "720p", "size": "16:9"},
		}); !errors.Is(err, ErrModelPriceNotConfigured) {
			t.Fatalf("unified video token with Output=0 must fail with ErrModelPriceNotConfigured, got %v", err)
		}
	})

	t.Run("unified_video_token_missing_seconds_zero_tokens", func(t *testing.T) {
		source := unifiedPricingFixture("chA", "v1", "tierA", 0, 0, billingdto.BillingModeToken)
		source.Capability = "video"
		source.Tiers[0].CostPricing = pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 100_000}
		logical := unifiedLogicalModel("lm-zero-tok", billingdto.BillingModeToken, 0)
		logical.OutputTokenPriceMicrocredits = 200_000
		svc := NewPricing(store, PricingDeps{
			Catalog:        fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
			LogicalCatalog: fakeLogicalPricingCatalog{items: map[string]*pricevalue.LogicalModelPricing{"lm-zero-tok": logical}},
			Users:          defaultPricingUsers(),
			Now:            func() time.Time { return now },
		})
		if _, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "tierA",
			LogicalModelID: "lm-zero-tok", PricePolicy: "unified", Quantity: 0,
			Context: map[string]string{"vquality": "720p", "size": "16:9"},
		}); !errors.Is(err, ErrModelPriceNotConfigured) {
			t.Fatalf("unified video token with zero formula tokens must fail, got %v", err)
		}
	})

	t.Run("channel_video_token_zero_output_price_and_zero_tokens", func(t *testing.T) {
		source := &billingdto.ChannelPricing{
			ChannelID: "chA", ModelKey: "v1", Capability: "video", BillingMode: billingdto.BillingModeToken,
			PriceCurrency: billingdto.PriceCurrencyCredits,
			Tiers: []billingdto.ChannelPriceTier{{
				ID: "t1", BillingMode: billingdto.BillingModeToken,
				InputTokenPriceMicrocredits: 500_000, OutputTokenPriceMicrocredits: 0,
				PriceConfigured: true, Enabled: true,
				CostPricing: pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 100_000},
			}},
		}
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v1": source}},
			Users:   defaultPricingUsers(),
			Now:     func() time.Time { return now },
		})
		if _, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "t1", Quantity: 5,
			Context: map[string]string{"vquality": "720p", "size": "16:9"},
		}); !errors.Is(err, ErrModelPriceNotConfigured) {
			t.Fatalf("channel video token with Output=0 must fail, got %v", err)
		}

		// 有输出单价但缺秒数导致公式 Token=0，同样必须拒绝。
		source.Tiers[0].OutputTokenPriceMicrocredits = 200_000
		if _, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "t1", Quantity: 0,
			Context: map[string]string{"vquality": "720p", "size": "16:9"},
		}); !errors.Is(err, ErrModelPriceNotConfigured) {
			t.Fatalf("channel video token with zero formula tokens must fail, got %v", err)
		}

		// 命中规则中输出单价为 0 时同样拦截。
		source.Tiers[0].TokenPriceRulesEnabled = true
		source.Tiers[0].TokenPriceRules = []pricevalue.TokenPriceRule{{
			Enabled: true, Weekdays: []int{1, 2, 3, 4, 5, 6, 7}, Start: "00:00", End: "24:00",
			InputTokenPriceMicrocredits: 100_000, OutputTokenPriceMicrocredits: 0,
		}}
		if _, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "v1", ChannelID: "chA", PriceTierID: "t1", Quantity: 5,
			Context: map[string]string{"vquality": "720p", "size": "16:9"},
		}); !errors.Is(err, ErrModelPriceNotConfigured) {
			t.Fatalf("channel video token with rule Output=0 must fail, got %v", err)
		}
	})

	t.Run("channel_fixed_request_zero_unit_price_rejected", func(t *testing.T) {
		source := unifiedPricingFixture("chA", "m0", "tier0", 0, 500_000, billingdto.BillingModeFixedRequest)
		svc := NewPricing(store, PricingDeps{
			Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00m0": source}},
			Users:   defaultPricingUsers(),
		})
		if _, err := svc.QuoteModelPrice(QuoteRequest{
			UserID: "u1", ModelKey: "m0", ChannelID: "chA", PriceTierID: "tier0", Quantity: 1,
		}); !errors.Is(err, ErrModelPriceNotConfigured) {
			t.Fatalf("channel fixed_request with unit=0 must fail, got %v", err)
		}
	})
}
