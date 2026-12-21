package billingrules

import (
	"errors"
	"testing"
)

func validPricing() *ImagePricing {
	return &ImagePricing{
		InputPriceMicrocredits: 100,
		FreeInputImages:        1,
		OutputTiers: []ImagePriceTier{
			{MaxPixels: 512 * 512, UnitPriceMicrocredits: 200},
			{MaxPixels: 1024 * 1024, UnitPriceMicrocredits: 500},
			{MaxPixels: 0, UnitPriceMicrocredits: 900},
		},
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(validPricing()); err != nil {
		t.Fatalf("valid pricing rejected: %v", err)
	}
	if err := Validate(nil); err == nil {
		t.Fatal("nil pricing must be rejected")
	}
	bad := []*ImagePricing{
		{InputPriceMicrocredits: -1, OutputTiers: []ImagePriceTier{{UnitPriceMicrocredits: 1}}},
		{FreeInputImages: 129, OutputTiers: []ImagePriceTier{{UnitPriceMicrocredits: 1}}},
		{InputPriceMicrocredits: 1, OutputTiers: nil},
		{InputPriceMicrocredits: 1, OutputTiers: []ImagePriceTier{{MaxPixels: 0, UnitPriceMicrocredits: 1}, {MaxPixels: 10, UnitPriceMicrocredits: 1}}},
		{InputPriceMicrocredits: 1, OutputTiers: []ImagePriceTier{{MaxPixels: 10, UnitPriceMicrocredits: 1}, {MaxPixels: 10, UnitPriceMicrocredits: 1}}},
		{InputPriceMicrocredits: 1, OutputTiers: []ImagePriceTier{{UnitPriceMicrocredits: -1}}},
	}
	for i, pricing := range bad {
		if err := Validate(pricing); err == nil {
			t.Fatalf("bad pricing #%d accepted", i)
		}
	}
}

func TestValidateUsage(t *testing.T) {
	valid := &ImageBillingUsage{InputImages: 1, Outputs: []ImageOutputUsage{{Index: 0, Width: 100, Height: 100}}}
	if err := ValidateUsage(valid); err != nil {
		t.Fatalf("valid usage rejected: %v", err)
	}
	bad := []*ImageBillingUsage{
		nil,
		{InputImages: -1, Outputs: []ImageOutputUsage{{Width: 1, Height: 1}}},
		{InputImages: 1},
		{InputImages: 1, Outputs: []ImageOutputUsage{{Index: 0, Width: 1, Height: 1}, {Index: 0, Width: 1, Height: 1}}},
		{InputImages: 1, Outputs: []ImageOutputUsage{{Index: 0, Width: -1, Height: 1}}},
		{InputImages: 1, Outputs: []ImageOutputUsage{{Index: 0, Width: 1, Height: 1_000_000}}},
	}
	for i, usage := range bad {
		if err := ValidateUsage(usage); err == nil {
			t.Fatalf("bad usage #%d accepted", i)
		}
	}
}

func TestAmountFreeInputsAndTiers(t *testing.T) {
	usage := &ImageBillingUsage{
		InputImages: 2,
		Outputs: []ImageOutputUsage{
			{Index: 0, Width: 512, Height: 512},
			{Index: 1, Width: 1024, Height: 1024},
			{Index: 2, Width: 2000, Height: 2000},
		},
	}
	// 1 张付费输入 100 + 200 + 500 + 900 = 1700；倍率 1.5x 向上取整到 2550 个万分之一（即 2550）。
	amount, err := Amount(validPricing(), usage, 15000)
	if err != nil {
		t.Fatalf("amount error: %v", err)
	}
	if amount != 2550 {
		t.Fatalf("amount = %d, want 2550", amount)
	}
	if _, err := Amount(validPricing(), usage, 0); err == nil {
		t.Fatal("zero multiplier must be rejected")
	}
}

func TestAmountSingleUnboundedTierIgnoresMissingDimensions(t *testing.T) {
	pricing := &ImagePricing{InputPriceMicrocredits: 0, OutputTiers: []ImagePriceTier{{MaxPixels: 0, UnitPriceMicrocredits: 300}}}
	amount, err := Amount(pricing, &ImageBillingUsage{Outputs: []ImageOutputUsage{{Index: 0}}}, 10000)
	if err != nil {
		t.Fatalf("amount error: %v", err)
	}
	if amount != 300 {
		t.Fatalf("amount = %d, want 300", amount)
	}
}

func TestReserveUsesHighestTier(t *testing.T) {
	amount, err := Reserve(validPricing(), 2, 2, 10000)
	if err != nil {
		t.Fatalf("reserve error: %v", err)
	}
	// 1 张付费输入 100 + 2 * 最高档 900 = 1900
	if amount != 1900 {
		t.Fatalf("amount = %d, want 1900", amount)
	}
	if _, err := Reserve(validPricing(), 0, 0, 10000); err == nil {
		t.Fatal("zero outputs must be rejected")
	}
}

func TestMapPricesPreservesValidationAndCopiesTiers(t *testing.T) {
	pricing := validPricing()
	mapped, err := MapPrices(pricing, func(price int64) (int64, error) { return price * 2, nil })
	if err != nil {
		t.Fatalf("map error: %v", err)
	}
	if mapped == pricing || mapped.OutputTiers[0].UnitPriceMicrocredits != 400 || pricing.OutputTiers[0].UnitPriceMicrocredits != 200 {
		t.Fatalf("mapped = %#v original = %#v", mapped, pricing)
	}
	if _, err := MapPrices(pricing, func(int64) (int64, error) { return 0, errors.New("boom") }); err == nil {
		t.Fatal("converter error must propagate")
	}
}

func TestOrderCostMicrocredits(t *testing.T) {
	if got := OrderCostMicrocredits(false, "", 100, 0, 1, 1); got != 0 {
		t.Fatalf("unconfigured pricing should yield 0, got %d", got)
	}
	if got := OrderCostMicrocredits(true, "", 25, 999, 3, 1); got != 75 {
		t.Fatalf("unit*qty cost mismatch: %d", got)
	}
	if got := OrderCostMicrocredits(true, "token", 25, 40, 0, 2); got != 80 {
		t.Fatalf("token billing should use output token price: %d", got)
	}
	if got := OrderCostMicrocredits(true, "", 10, 0, 1, 1); got != 10 {
		t.Fatalf("cost quantity defaults to 1: %d", got)
	}
	if got := OrderCostMicrocredits(true, "", -1, 0, 1, 1); got != 0 {
		t.Fatalf("negative unit should yield 0, got %d", got)
	}
}
