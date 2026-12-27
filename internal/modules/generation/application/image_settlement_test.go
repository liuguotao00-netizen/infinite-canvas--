package application

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	pricevalue "mfncanvas/internal/shared/pricing"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func imageUsagePricingJSON(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(pricevalue.ImagePricing{
		InputPriceMicrocredits: 500_000,
		FreeInputImages:        0,
		OutputTiers: []pricevalue.ImagePriceTier{
			{MaxPixels: 1_000_000, UnitPriceMicrocredits: 2_000_000},
			{MaxPixels: 0, UnitPriceMicrocredits: 4_000_000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCanvasImageSuccessRecordsRealUsageAndSettlesByPixels(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "image-usage-success", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		ReservedAmountMicrocredits: 10_000_000, AmountMicrocredits: 10_000_000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: 10_000_000,
		ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 2, RequestHash: "image-usage-success",
	}, 20_000_000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-image-usage", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-image",
		InputJSON: `{"config":{"size":"512x512","count":1}}`,
	})
	result := map[string]any{
		"mode":     "image",
		"response": json.RawMessage(`{"data":[{"url":"https://example.test/a.png"},{"url":"https://example.test/b.png"}]}`),
		"media": []any{
			map[string]any{"mediaType": "image", "url": "https://example.test/a.png"},
			map[string]any{"mediaType": "image", "url": "https://example.test/b.png"},
		},
	}
	svc := billingFinalizeService(store, nil)
	if err := svc.succeedUnifiedTask(t.Context(), task, "worker-test", result, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	storedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if storedTask.Status != taskstate.TaskStatusSucceeded {
		t.Fatalf("task=%+v", storedTask)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusSettled {
		t.Fatalf("canvas_image order must settle with recorded usage: %#v", storedOrder)
	}
	if strings.TrimSpace(storedOrder.ImageUsageJSON) == "" || !storedOrder.UsageAvailable {
		t.Fatalf("image usage evidence missing: %#v", storedOrder)
	}
	// 2 张 512x512（<=1MP 档 2 积分/张） = 4 积分。
	if storedOrder.Quantity != 2 || storedOrder.ActualAmountMicrocredits != 4_000_000 {
		t.Fatalf("image actual = %#v", storedOrder)
	}
}

func TestCanvasImageWithDifferentOutputPixelsSettlesEachPixelTier(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "image-usage-pixels", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		ReservedAmountMicrocredits: 12_000_000, AmountMicrocredits: 12_000_000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: 12_000_000,
		ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 2, RequestHash: "image-usage-pixels",
	}, 20_000_000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-image-pixels", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-image-2",
		InputJSON: `{"config":{"size":"1024x1024","count":2}}`,
	})
	usage := billingdto.ImageBillingUsage{
		InputImages: 0,
		Outputs: []billingdto.ImageOutputUsage{
			{Index: 0, Width: 512, Height: 512},
			{Index: 1, Width: 1024, Height: 1024},
		},
		Source: "canvas_image",
	}
	usageRaw, _ := json.Marshal(usage)
	order.ImageUsageJSON = string(usageRaw)
	if err := store.Table("billing_orders").Where("id = ?", order.ID).Update("image_usage_json", string(usageRaw)).Error; err != nil {
		t.Fatal(err)
	}
	svc := billingFinalizeService(store, nil)
	if err := svc.succeedUnifiedTask(t.Context(), task, "worker-test", map[string]any{"mode": "image", "media": []any{map[string]any{"mediaType": "image", "url": "https://example.test/x.png"}}}, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	// 512x512 -> 2 积分；1024x1024 (1,048,576 > 1,000,000) -> 第二档 4 积分；合计 6 积分。
	if storedOrder.Status != billingdto.BillingStatusSettled || storedOrder.Quantity != 2 || storedOrder.ActualAmountMicrocredits != 6_000_000 {
		t.Fatalf("different pixel tiers order = %#v", storedOrder)
	}
}

func TestCanvasImageMissingUsageEvidenceMarksUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := seedGenerationBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "image-usage-missing", Capability: "image", BillingMode: billingdto.BillingModeImageUsage,
		ReservedAmountMicrocredits: 10_000_000, AmountMicrocredits: 10_000_000,
		ChargeLimitSet: true, ChargeLimitMicrocredits: 10_000_000,
		ImagePricingJSON: imageUsagePricingJSON(t), ImageMaxOutputImages: 1, RequestHash: "image-usage-missing",
	}, 20_000_000)
	task := createRunningGenerationTask(t, store, generationdto.Task{
		ID: "task-image-missing", Type: "canvas_image", BillingOrderID: order.ID, ProviderRequestID: "up-image-3",
		InputJSON: `{"config":{"count":1}}`,
	})
	svc := billingFinalizeService(store, nil)
	if err := svc.succeedUnifiedTask(t.Context(), task, "worker-test", map[string]any{"mode": "image"}, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if storedOrder.Status != billingdto.BillingStatusUncertain || storedOrder.ErrorText == "" {
		t.Fatalf("missing image usage must be uncertain: %#v", storedOrder)
	}
}
