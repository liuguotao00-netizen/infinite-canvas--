package repository

import (
	"encoding/json"
	database "mfncanvas/internal/platform/database"

	billingdto "mfncanvas/internal/modules/billing/dto"

	pricevalue "mfncanvas/internal/shared/pricing"
	"strings"
	"testing"
)

func imageBillingFixtures(t *testing.T, outputCount int, reservedMicro int64, maxOutputs int64) *billingdto.BillingOrder {
	t.Helper()
	pricing := pricevalue.ImagePricing{
		InputPriceMicrocredits: 1_000,
		FreeInputImages:        0,
		OutputTiers:            []pricevalue.ImagePriceTier{{MaxPixels: 10_000_000, UnitPriceMicrocredits: 2_000_000}},
	}
	usage := billingdto.ImageBillingUsage{
		InputImages: 1,
		Outputs:     make([]billingdto.ImageOutputUsage, outputCount),
	}
	for i := range usage.Outputs {
		usage.Outputs[i] = billingdto.ImageOutputUsage{Index: i, Width: 512, Height: 512}
	}
	pricingJSON, err := json.Marshal(pricing)
	if err != nil {
		t.Fatal(err)
	}
	usageJSON, err := json.Marshal(usage)
	if err != nil {
		t.Fatal(err)
	}
	return &billingdto.BillingOrder{
		BillingMode:                billingdto.BillingModeImageUsage,
		ImagePricingJSON:           string(pricingJSON),
		ImageUsageJSON:             string(usageJSON),
		ImageMaxOutputImages:       maxOutputs,
		ReservedAmountMicrocredits: reservedMicro,
		MultiplierBasisPoints:      10_000,
	}
}

func TestComputeBillingSettleAmountImageExceedsMaxOutputs(t *testing.T) {
	store := NewStore(database.OpenTestDB(t))

	order := imageBillingFixtures(t, 3, 50_000_000, 2)
	_, _, uncertain, err := store.computeBillingSettleAmount(order, SettlementEvidence{})
	if err == nil || !uncertain {
		t.Fatalf("expected uncertain error, got uncertain=%v err=%v", uncertain, err)
	}
	if !strings.Contains(err.Error(), "预授权上限") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestComputeBillingSettleAmountImageExceedsReservedHold(t *testing.T) {
	store := NewStore(database.OpenTestDB(t))

	order := imageBillingFixtures(t, 1, 1_000, 10)
	_, _, uncertain, err := store.computeBillingSettleAmount(order, SettlementEvidence{})
	if err == nil || !uncertain {
		t.Fatalf("expected uncertain error, got uncertain=%v err=%v", uncertain, err)
	}
	if !strings.Contains(err.Error(), "超过预授权") {
		t.Fatalf("unexpected error: %v", err)
	}
}
