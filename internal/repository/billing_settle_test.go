package repository

import (
	"encoding/json"
	"strings"
	"testing"

	"mfncanvas/internal/model"
)

func imageBillingFixtures(t *testing.T, outputCount int, reservedMicro int64, maxOutputs int64) *model.BillingOrder {
	t.Helper()
	pricing := model.ImagePricing{
		InputPriceMicrocredits: 1_000,
		FreeInputImages:        0,
		OutputTiers:            []model.ImagePriceTier{{MaxPixels: 10_000_000, UnitPriceMicrocredits: 2_000_000}},
	}
	usage := model.ImageBillingUsage{
		InputImages: 1,
		Outputs:     make([]model.ImageOutputUsage, outputCount),
	}
	for i := range usage.Outputs {
		usage.Outputs[i] = model.ImageOutputUsage{Index: i, Width: 512, Height: 512}
	}
	pricingJSON, err := json.Marshal(pricing)
	if err != nil {
		t.Fatal(err)
	}
	usageJSON, err := json.Marshal(usage)
	if err != nil {
		t.Fatal(err)
	}
	return &model.BillingOrder{
		BillingMode:                model.BillingModeImageUsage,
		ImagePricingJSON:           string(pricingJSON),
		ImageUsageJSON:             string(usageJSON),
		ImageMaxOutputImages:       maxOutputs,
		ReservedAmountMicrocredits: reservedMicro,
		MultiplierBasisPoints:      10_000,
	}
}

func TestComputeBillingSettleAmountImageExceedsMaxOutputs(t *testing.T) {
	order := imageBillingFixtures(t, 3, 50_000_000, 2)
	_, _, uncertain, err := computeBillingSettleAmount(order)
	if err == nil || !uncertain {
		t.Fatalf("expected uncertain error, got uncertain=%v err=%v", uncertain, err)
	}
	if !strings.Contains(err.Error(), "预授权上限") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestComputeBillingSettleAmountImageExceedsReservedHold(t *testing.T) {
	order := imageBillingFixtures(t, 1, 1_000, 10)
	_, _, uncertain, err := computeBillingSettleAmount(order)
	if err == nil || !uncertain {
		t.Fatalf("expected uncertain error, got uncertain=%v err=%v", uncertain, err)
	}
	if !strings.Contains(err.Error(), "超过预授权") {
		t.Fatalf("unexpected error: %v", err)
	}
}