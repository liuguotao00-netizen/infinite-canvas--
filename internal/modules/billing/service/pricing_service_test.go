package service

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	database "mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
)

type fakePricingCatalog struct {
	items map[string]*billingdto.ChannelPricing
	err   error
}

func (f fakePricingCatalog) LoadChannelPricing(_ *gorm.DB, channelID, modelKey string) (*billingdto.ChannelPricing, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.items[channelID+"\x00"+modelKey], nil
}

type fakeUserPricing struct {
	effective string
	groups    map[string]billingdto.UserGroupPricing
}

func (f fakeUserPricing) EffectiveGroupCode(_ *gorm.DB, userID string, at time.Time) (string, string, error) {
	return f.effective, "", nil
}
func (f fakeUserPricing) UserGroup(_ *gorm.DB, code string) (*billingdto.UserGroupPricing, error) {
	if g, ok := f.groups[code]; ok {
		return &g, nil
	}
	return nil, nil
}

type fakeTokenParser struct{ usage billingdto.TokenUsage }

func (f fakeTokenParser) ParseTokenUsage(body []byte, capability string) billingdto.TokenUsage {
	return f.usage
}

func defaultPricingUsers() fakeUserPricing {
	return fakeUserPricing{effective: "default", groups: map[string]billingdto.UserGroupPricing{
		"default": {Code: "default", RatioBasisPoints: 10000, PointsPerUSDMicrocredits: 7 * billingdto.CreditScale, PointsPerCNYMicrocredits: billingdto.CreditScale},
	}}
}

func billingPricingFixture(channelID, modelKey string) *billingdto.ChannelPricing {
	return &billingdto.ChannelPricing{
		ChannelID: channelID, ModelKey: modelKey, Capability: "text", BillingMode: billingdto.BillingModeFixedRequest,
		PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 3,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: "tier-1", BillingMode: billingdto.BillingModeFixedRequest, UnitPriceMicrocredits: 1_000_000,
			PriceConfigured: true, Enabled: true,
		}},
	}
}

func TestQuoteModelPriceFixedRequestUsesGroupAndOverride(t *testing.T) {
	store := database.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	overrides, _ := json.Marshal([]map[string]any{{"modelKey": "m1", "ratioBasisPoints": 15000}})
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"ch1\x00m1": billingPricingFixture("ch1", "m1")}},
		Users: fakeUserPricing{effective: "vip", groups: map[string]billingdto.UserGroupPricing{
			"vip": {Code: "vip", RatioBasisPoints: 20000, PointsPerUSDMicrocredits: 7_000_000, PointsPerCNYMicrocredits: 1_000_000, ModelOverridesJSON: string(overrides)},
		}},
		Now: func() time.Time { return now },
	})
	quote, err := svc.QuoteModelPrice(QuoteRequest{UserID: "u1", ModelKey: "m1", ChannelID: "ch1", PriceTierID: "tier-1", Quantity: 2})
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	// 10000 policy * 20000 group * 15000 override => 30000 BPS
	if quote.MultiplierBPS != 30000 {
		t.Fatalf("multiplier = %d", quote.MultiplierBPS)
	}
	// 1_000_000 * 2 * 30000 / 10000
	if quote.AmountMicrocredits != 6_000_000 || quote.ReservedHoldMicrocredits != 6_000_000 {
		t.Fatalf("amount/reserved = %d/%d", quote.AmountMicrocredits, quote.ReservedHoldMicrocredits)
	}
	if quote.GroupCode != "vip" || quote.ChannelID != "ch1" || quote.TierID != "tier-1" {
		t.Fatalf("identity fields = %#v", quote)
	}
}

func TestQuoteModelPriceMissingChannelOrTier(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := NewPricing(store, PricingDeps{Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{}}})
	if _, err := svc.QuoteModelPrice(QuoteRequest{ModelKey: "m1"}); !errors.Is(err, ErrModelPriceNotConfigured) {
		t.Fatalf("empty channel err = %v", err)
	}
	if _, err := svc.QuoteModelPrice(QuoteRequest{ModelKey: "m1", ChannelID: "ch1", PriceTierID: "tier-1"}); !errors.Is(err, ErrModelPriceNotConfigured) {
		t.Fatalf("missing channel err = %v", err)
	}
	source := billingPricingFixture("ch1", "m1")
	svc = NewPricing(store, PricingDeps{Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"ch1\x00m1": source}}})
	if _, err := svc.QuoteModelPrice(QuoteRequest{ModelKey: "m1", ChannelID: "ch1"}); !errors.Is(err, ErrModelPriceNotConfigured) {
		t.Fatalf("missing tier err = %v", err)
	}
}

func TestQuoteModelPriceTokenAndVideoHold(t *testing.T) {
	store := database.OpenTestDB(t)
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	source := &billingdto.ChannelPricing{
		ChannelID: "ch1", ModelKey: "v1", Capability: "video", BillingMode: billingdto.BillingModeToken,
		PriceCurrency: billingdto.PriceCurrencyCredits,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: "t1", BillingMode: billingdto.BillingModeToken,
			InputTokenPriceMicrocredits: 100_000, OutputTokenPriceMicrocredits: 200_000,
			PriceConfigured: true, Enabled: true,
		}},
	}
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"ch1\x00v1": source}},
		Now:     func() time.Time { return now },
	})
	quote, err := svc.QuoteModelPrice(QuoteRequest{
		ModelKey: "v1", ChannelID: "ch1", PriceTierID: "t1", Quantity: 50,
		Context: map[string]string{"estimatedInputTokens": "100"},
	})
	if err != nil {
		t.Fatalf("token quote: %v", err)
	}
	// 视频 token 只按输出计费：50 * 200000 * 10000 / 1e10 = 10 microcredits；hold 110% = 11
	if quote.AmountMicrocredits != 10 || quote.ReservedHoldMicrocredits != 11 || quote.VideoFormulaTokens != 50 {
		t.Fatalf("quote = %#v", quote)
	}
}

func TestQuoteModelPriceImageUsageCapsOutputs(t *testing.T) {
	store := database.OpenTestDB(t)
	source := &billingdto.ChannelPricing{
		ChannelID: "ch1", ModelKey: "img", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		PriceCurrency: billingdto.PriceCurrencyCredits, ImageMaxOutputs: 1,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: "t1", BillingMode: billingdto.BillingModeImageUsage, PriceConfigured: true, Enabled: true,
			ImagePricing: &pricevalue.ImagePricing{InputPriceMicrocredits: 100, FreeInputImages: 0, OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 10_000, UnitPriceMicrocredits: 500}}},
		}},
	}
	svc := NewPricing(store, PricingDeps{Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"ch1\x00img": source}}})
	quote, err := svc.QuoteModelPrice(QuoteRequest{ModelKey: "img", ChannelID: "ch1", PriceTierID: "t1", Quantity: 3, ImageInputs: 1, ImageOutputs: 3})
	if err != nil {
		t.Fatalf("image quote: %v", err)
	}
	if quote.Quantity != 1 || quote.ImageMaxOutputImages != 1 || quote.ImageInputImages != 1 {
		t.Fatalf("image caps = %#v", quote)
	}
}

func TestReserveBillingForModelIdempotentAndBalance(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := NewPricing(store, PricingDeps{Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{
		"ch1\x00m1": billingPricingFixture("ch1", "m1"),
	}}, Users: defaultPricingUsers()})
	if _, err := billingrepository.NewStore(store).AddPoolAvailable("u1", billingdto.CreditPoolGeneral, 10_000_000); err != nil {
		t.Fatalf("seed credits: %v", err)
	}
	req := ReserveBillingRequest{UserID: "u1", IdempotencyKey: "idem-1", ModelKey: "m1", Capability: "text", ChannelID: "ch1", Quantity: 2, PriceTierID: "tier-1"}
	first, err := svc.ReserveBillingForModel(req)
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	second, err := svc.ReserveBillingForModel(req)
	if err != nil {
		t.Fatalf("reserve replay: %v", err)
	}
	if first.ID == "" || first.ID != second.ID {
		t.Fatalf("idempotency mismatch %q vs %q", first.ID, second.ID)
	}
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 8_000_000 || account.ReservedMicrocredits != 2_000_000 {
		t.Fatalf("account = %#v", account)
	}
	if first.ReservedAmountMicrocredits != 2_000_000 || first.ChargeLimitMicrocredits != 2_000_000 || !first.ChargeLimitSet {
		t.Fatalf("order snapshot = %#v", first)
	}
}

func TestReserveBillingForModelInsufficientCreditsReturnsBusinessError(t *testing.T) {
	cases := []struct {
		name       string
		capability string
		wantMsg    string
	}{
		{name: "general", capability: "text", wantMsg: "算力点不足"},
		{name: "video", capability: "video", wantMsg: "视频算力不足"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := database.OpenTestDB(t)
			pricing := billingPricingFixture("ch1", "m1")
			pricing.Capability = tc.capability
			svc := NewPricing(store, PricingDeps{Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{
				"ch1\x00m1": pricing,
			}}, Users: defaultPricingUsers()})
			_, err := svc.ReserveBillingForModel(ReserveBillingRequest{UserID: "u1", IdempotencyKey: "idem-insufficient-" + tc.capability, ModelKey: "m1", Capability: tc.capability, ChannelID: "ch1", Quantity: 2, PriceTierID: "tier-1"})
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("expected business error, got %T %v", err, err)
			}
			if appErr.Status != 402 || appErr.Reason != kernel.ReasonInsufficientPoolCredits || appErr.Message != tc.wantMsg {
				t.Fatalf("unexpected error: %#v", appErr)
			}
		})
	}
}

func TestRecordBillingTokenUsageAndUncertain(t *testing.T) {
	store := database.OpenTestDB(t)
	source := &billingdto.ChannelPricing{
		ChannelID: "ch1", ModelKey: "tm", Capability: "text", BillingMode: billingdto.BillingModeToken,
		PriceCurrency: billingdto.PriceCurrencyCredits,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: "t1", BillingMode: billingdto.BillingModeToken, InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 20,
			PriceConfigured: true, Enabled: true,
		}},
	}
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"ch1\x00tm": source}},
		Users:   defaultPricingUsers(),
		Tokens:  fakeTokenParser{usage: billingdto.TokenUsage{InputTokens: 120, OutputTokens: 80, CachedTokens: 10, Available: true}},
	})
	if _, err := billingrepository.NewStore(store).AddPoolAvailable("u1", billingdto.CreditPoolGeneral, 5_000_000); err != nil {
		t.Fatal(err)
	}
	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "tok-1", ModelKey: "tm", Capability: "text", ChannelID: "ch1",
		Quantity: 100, PriceTierID: "t1", Context: map[string]string{"estimatedInputTokens": "100"},
	})
	if err != nil {
		t.Fatalf("reserve token order: %v", err)
	}
	if err := svc.RecordBillingTokenUsage(order.ID, []byte(`{"usage":{"prompt_tokens":120,"completion_tokens":80}}`)); err != nil {
		t.Fatalf("record usage: %v", err)
	}
	stored, err := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.UsageAvailable || stored.InputTokens != 120 || stored.OutputTokens != 80 || stored.CachedTokens != 10 {
		t.Fatalf("stored usage = %#v", stored)
	}
	if err := MarkBillingUncertain(store, order.ID, ""); err != nil {
		t.Fatalf("mark uncertain: %v", err)
	}
	stored, _ = billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.Status != billingdto.BillingStatusUncertain || stored.ErrorText != "结算待核对" {
		t.Fatalf("uncertain state = %#v", stored)
	}
}

func TestQuoteRequiresCatalogAndUsersOnCriticalPath(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := NewPricing(store, PricingDeps{})
	if _, err := svc.QuoteModelPrice(QuoteRequest{ModelKey: "m1", ChannelID: "ch1", PriceTierID: "tier-1"}); !errors.Is(err, ErrPricingCatalogUnavailable) {
		t.Fatalf("missing catalog err = %v", err)
	}
	svc = NewPricing(store, PricingDeps{Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{
		"ch1\x00m1": billingPricingFixture("ch1", "m1"),
	}}})
	if _, err := svc.QuoteModelPrice(QuoteRequest{UserID: "u1", ModelKey: "m1", ChannelID: "ch1", PriceTierID: "tier-1", Quantity: 1}); !errors.Is(err, ErrPricingUsersUnavailable) {
		t.Fatalf("missing users err = %v", err)
	}
}

func TestDeriveBillingUsageKeepsVideoQualityAndReserveSharesQuote(t *testing.T) {
	usage := DeriveBillingUsage("video", map[string]any{"videoSeconds": "8", "vquality": "720p"}, 0, 1, 4, "tier-v")
	if usage.Quantity != 8 || usage.Context["videoSeconds"] != "8" || usage.Context["vquality"] != "720p" {
		t.Fatalf("usage = %#v", usage)
	}
	if usage.ReferenceVideoCount != 1 || usage.ReferenceVideoSeconds != 4 || usage.PriceTierID != "tier-v" {
		t.Fatalf("reference usage = %#v", usage)
	}
	quote := QuoteRequestFromUsage("u1", "vm", "ch1", usage)
	reserve := ReserveRequestFromQuote(quote, "idem-v", "video", "", "create_task:video")
	if reserve.Quantity != quote.Quantity || reserve.PriceTierID != quote.PriceTierID || reserve.Context["vquality"] != quote.Context["vquality"] {
		t.Fatalf("reserve drifted from quote: quote=%#v reserve=%#v", quote, reserve)
	}
	if reserve.ReferenceVideoCount != 1 || reserve.ReferenceVideoSeconds != 4 {
		t.Fatalf("reserve lost reference video: %#v", reserve)
	}
}
