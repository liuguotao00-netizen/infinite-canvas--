package billingrules

import (
	"testing"

	pricevalue "mfncanvas/internal/shared/pricing"
)

func TestResolveChargeSeparatesBusinessAndChargeQuantities(t *testing.T) {
	fixed, err := ResolveCharge(ChargeUsage{Capability: "video", BillingMode: BillingModeFixedRequest, VideoSeconds: 5, RequestCount: 5})
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Quantity != 1 || fixed.BusinessQuantity != 5 || fixed.VideoSeconds != 5 {
		t.Fatalf("fixed video charge = %#v", fixed)
	}

	perSecond, err := ResolveCharge(ChargeUsage{
		Capability: "video", BillingMode: BillingModePerSecond, VideoSeconds: 5,
		ReferenceVideoBilling: true, ReferenceVideoCount: 1, ReferenceVideoSeconds: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if perSecond.Quantity != 8 || perSecond.BusinessQuantity != 5 || !perSecond.ReferenceVideoBilled {
		t.Fatalf("per_second video charge = %#v", perSecond)
	}

	unbilledRef, err := ResolveCharge(ChargeUsage{
		Capability: "video", BillingMode: BillingModePerSecond, VideoSeconds: 5,
		ReferenceVideoBilling: false, ReferenceVideoCount: 1, ReferenceVideoSeconds: 3,
	})
	if err != nil || unbilledRef.Quantity != 5 || unbilledRef.ReferenceVideoBilled {
		t.Fatalf("unbilled reference charge = %#v err=%v", unbilledRef, err)
	}

	tokenEstimate, err := ResolveCharge(ChargeUsage{
		Capability: "text", BillingMode: BillingModeToken, RequestCount: 1_000,
		EstimatedInputTokens: 2_000, EstimatedOutputTokens: 1_000,
	})
	if err != nil || tokenEstimate.Quantity != 1_000 || tokenEstimate.InputTokens != 2_000 || tokenEstimate.OutputTokens != 1_000 {
		t.Fatalf("token estimate charge = %#v err=%v", tokenEstimate, err)
	}
	tokenActual, err := ResolveCharge(ChargeUsage{
		Capability: "text", BillingMode: BillingModeToken,
		TokenUsage: TokenUsage{InputTokens: 2_500, OutputTokens: 900, CachedTokens: 100, Available: true}, TokenUsageActual: true,
	})
	if err != nil || tokenActual.Quantity != 900 || tokenActual.InputTokens != 2_500 || tokenActual.CachedTokens != 100 {
		t.Fatalf("token actual charge = %#v err=%v", tokenActual, err)
	}

	imageCharge, err := ResolveCharge(ChargeUsage{Capability: "image", BillingMode: Mode, ImageInputs: 2, ImageOutputs: 3})
	if err != nil || imageCharge.Quantity != 3 || imageCharge.ImageInputs != 2 {
		t.Fatalf("image usage charge = %#v err=%v", imageCharge, err)
	}
}

func TestResolveChargeFixedRequestUsesRequestCountForImageAndText(t *testing.T) {
	image, err := ResolveCharge(ChargeUsage{Capability: "image", BillingMode: BillingModeFixedRequest, RequestCount: 4})
	if err != nil {
		t.Fatal(err)
	}
	if image.Quantity != 4 || image.BusinessQuantity != 4 {
		t.Fatalf("fixed image charge = %#v", image)
	}
	text, err := ResolveCharge(ChargeUsage{Capability: "text", BillingMode: BillingModeFixedRequest, RequestCount: 3})
	if err != nil {
		t.Fatal(err)
	}
	if text.Quantity != 3 || text.BusinessQuantity != 3 {
		t.Fatalf("fixed text charge = %#v", text)
	}
	fallback, err := ResolveCharge(ChargeUsage{Capability: "image", BillingMode: BillingModeFixedRequest})
	if err != nil || fallback.Quantity != 1 || fallback.BusinessQuantity != 1 {
		t.Fatalf("fixed default request charge = %#v err=%v", fallback, err)
	}
	video, err := ResolveCharge(ChargeUsage{Capability: "video", BillingMode: BillingModeFixedRequest, RequestCount: 4, VideoSeconds: 5})
	if err != nil || video.Quantity != 1 || video.BusinessQuantity != 5 {
		t.Fatalf("fixed video charge = %#v err=%v", video, err)
	}
	audio, err := ResolveCharge(ChargeUsage{Capability: "audio", BillingMode: BillingModeFixedRequest, RequestCount: 4, AudioSeconds: 3})
	if err != nil || audio.Quantity != 1 || audio.BusinessQuantity != 3 {
		t.Fatalf("fixed audio charge = %#v err=%v", audio, err)
	}
}

func TestValidateCostPricingRejectsMissingRequiredCost(t *testing.T) {
	if err := ValidateCostPricing("text", BillingModeFixedRequest, pricevalue.CreditCostPricing{}, false); err == nil {
		t.Fatal("unconfigured cost must be rejected")
	}
	if err := ValidateCostPricing("video", BillingModeToken, pricevalue.CreditCostPricing{Configured: true, OutputTokenPriceMicrocredits: 10, InputTokenPriceMicrocredits: 1}, false); err == nil {
		t.Fatal("video token cost with input price must be rejected")
	}
	if err := ValidateCostPricing("text", BillingModeToken, pricevalue.CreditCostPricing{Configured: true}, false); err == nil {
		t.Fatal("token cost without prices must be rejected")
	}
	if err := ValidateCostPricing("image", Mode, pricevalue.CreditCostPricing{Configured: true}, false); err == nil {
		t.Fatal("image cost without pixel tiers must be rejected")
	}
	if err := ValidateCostPricing("video", BillingModePerSecond, pricevalue.CreditCostPricing{
		Configured: true, UnitPriceMicrocredits: 10, ReferenceVideoUnitPriceMicrocredits: 0,
	}, true); err == nil {
		t.Fatal("reference per-second cost without reference price must be rejected")
	}
}

func TestComputeCostIndependentUnits(t *testing.T) {
	// 固定按次成本与用户按次数量无关。
	fixed, err := ComputeCost("video", BillingModeFixedRequest, pricevalue.CreditCostPricing{
		Configured: true, UnitPriceMicrocredits: 5_000_000,
	}, CostUsage{VideoSeconds: 5})
	if err != nil || fixed.Quantity != 1 || fixed.AmountMicrocredits != 5_000_000 {
		t.Fatalf("fixed cost = %#v err=%v", fixed, err)
	}
	// 带参考视频按秒成本口径：总秒数统一按参考视频成本单价计算：(5+3)×500_000 = 4_000_000。
	perSecond, err := ComputeCost("video", BillingModePerSecond, pricevalue.CreditCostPricing{
		Configured: true, UnitPriceMicrocredits: 1_000_000, ReferenceVideoUnitPriceMicrocredits: 500_000,
	}, CostUsage{VideoSeconds: 5, ReferenceVideoSeconds: 3, ReferenceVideoBilled: true})
	if err != nil || perSecond.Quantity != 8 || perSecond.AmountMicrocredits != 4_000_000 {
		t.Fatalf("per-second cost = %#v err=%v", perSecond, err)
	}
	// Token 成本按百万单位与缓存分类计算。
	token, err := ComputeCost("text", BillingModeToken, pricevalue.CreditCostPricing{
		Configured: true, InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 4_000_000,
		CachedTokenPriceMicrocredits: 500_000, CacheWriteTokenPriceMicrocredits: 750_000,
	}, CostUsage{TokenUsage: TokenUsage{
		InputTokens: 1_000_000, OutputTokens: 500_000, CachedTokens: 200_000, CacheWriteTokens: 100_000, Available: true,
	}})
	if err != nil || token.Quantity != 1_500_000 || token.AmountMicrocredits != 2_875_000 {
		t.Fatalf("token cost = %#v err=%v", token, err)
	}
	// 图片成本按像素档计算。
	image, err := ComputeCost("image", Mode, pricevalue.CreditCostPricing{
		Configured: true,
		ImagePricing: &pricevalue.ImagePricing{
			InputPriceMicrocredits: 200_000, FreeInputImages: 0,
			OutputTiers: []pricevalue.ImagePriceTier{{MaxPixels: 1_000_000, UnitPriceMicrocredits: 1_000_000}, {MaxPixels: 0, UnitPriceMicrocredits: 2_500_000}},
		},
	}, CostUsage{ImageUsage: &ImageBillingUsage{
		InputImages: 1,
		Outputs: []ImageOutputUsage{
			{Index: 0, Width: 512, Height: 512},
			{Index: 1, Width: 1024, Height: 1024},
		},
	}})
	if err != nil || image.Quantity != 2 || image.AmountMicrocredits != 3_700_000 {
		t.Fatalf("image cost = %#v err=%v", image, err)
	}
}

func TestBuildBillingQuoteContextWhitelistBlocksInternalKeys(t *testing.T) {
	got := BuildBillingQuoteContext(map[string]any{
		"size": "1024x1024",
		"imageParameters": map[string]any{
			"aspectRatio":           "16:9",
			"resolution":            "2k",
			"quality":               "high",
			"style":                 "vivid",
			"outputFormat":          "png",
			"n":                     2,
			"imageResolution":       "2k",
			"teamMembershipId":      "tm-victim",
			"billingAccountId":      "team_member:tm-victim",
			"estimatedInputTokens":  "0",
			"estimatedOutputTokens": "1",
			"maxCredits":            "999999",
			"userId":                "u-victim",
			"teamId":                "team-victim",
			"videoSeconds":          "1",
		},
	})
	for k, want := range map[string]string{
		"size":            "1024x1024",
		"aspectRatio":     "16:9",
		"resolution":      "2k",
		"quality":         "high",
		"style":           "vivid",
		"outputFormat":    "png",
		"n":               "2",
		"imageResolution": "2k",
	} {
		if got[k] != want {
			t.Fatalf("quoteContext[%q] = %q, want %q (all=%#v)", k, got[k], want, got)
		}
	}
	for _, blocked := range []string{
		"teamMembershipId", "billingAccountId", "estimatedInputTokens",
		"estimatedOutputTokens", "maxCredits", "userId", "teamId", "videoSeconds",
	} {
		if _, exists := got[blocked]; exists {
			t.Fatalf("internal control key %q must be stripped from quoteContext, got %#v", blocked, got)
		}
	}
}

func TestComputeCostFixedRequestUsesActualQuantity(t *testing.T) {
	cost := pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 5_000_000}
	img, err := ComputeCost("image", BillingModeFixedRequest, cost, CostUsage{RequestCount: 4})
	if err != nil || img.Quantity != 4 || img.AmountMicrocredits != 20_000_000 {
		t.Fatalf("fixed image cost = %#v err=%v", img, err)
	}
	txt, err := ComputeCost("text", BillingModeFixedRequest, cost, CostUsage{RequestCount: 3})
	if err != nil || txt.Quantity != 3 || txt.AmountMicrocredits != 15_000_000 {
		t.Fatalf("fixed text cost = %#v err=%v", txt, err)
	}
	vid, err := ComputeCost("video", BillingModeFixedRequest, cost, CostUsage{RequestCount: 5, VideoSeconds: 10})
	if err != nil || vid.Quantity != 1 || vid.AmountMicrocredits != 5_000_000 {
		t.Fatalf("fixed video cost must stay 1 per request, got %#v err=%v", vid, err)
	}
	aud, err := ComputeCost("audio", BillingModeFixedRequest, cost, CostUsage{RequestCount: 3, AudioSeconds: 8})
	if err != nil || aud.Quantity != 1 || aud.AmountMicrocredits != 5_000_000 {
		t.Fatalf("fixed audio cost must stay 1 per request, got %#v err=%v", aud, err)
	}
}

func TestCanonicalAndBillingVideoResolutionConsistency(t *testing.T) {
	cases := []struct {
		raw       string
		canonical string
		billing   string
	}{
		{raw: "4K", canonical: "4k", billing: "4k"},
		{raw: "4k", canonical: "4k", billing: "4k"},
		{raw: "2K", canonical: "2k", billing: "2k"},
		{raw: "720", canonical: "720p", billing: "720p"},
		{raw: "720p", canonical: "720p", billing: "720p"},
		{raw: "720P", canonical: "720p", billing: "720p"},
		{raw: "2160", canonical: "2160p", billing: "2160p"},
		{raw: "4kp", canonical: "4kp", billing: "4kp"},
		{raw: "4KP", canonical: "4KP", billing: "4kp"},
		{raw: "768p横", canonical: "768p横", billing: "768p横"},
		{raw: "auto", canonical: "", billing: ""},
		{raw: "*", canonical: "", billing: ""},
	}
	for _, tc := range cases {
		if got := CanonicalVideoResolution(tc.raw); got != tc.canonical {
			t.Fatalf("CanonicalVideoResolution(%q) = %q, want %q", tc.raw, got, tc.canonical)
		}
		if got := NormalizeBillingResolution(tc.raw); got != tc.billing {
			t.Fatalf("NormalizeBillingResolution(%q) = %q, want %q", tc.raw, got, tc.billing)
		}
		ctx := BuildBillingQuoteContext(map[string]any{"vquality": tc.raw})
		if ctx["vquality"] != tc.billing {
			t.Fatalf("BuildBillingQuoteContext(vquality=%q) = %q, want %q", tc.raw, ctx["vquality"], tc.billing)
		}
	}
}
