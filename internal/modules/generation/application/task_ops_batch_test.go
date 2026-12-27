package application

import (
	"fmt"
	"testing"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
)

func TestTaskSummariesForOutputUsesBatchBillingOrders(t *testing.T) {
	batchCalls := 0
	singleCalls := 0
	var capturedIDs []string
	svc := Service{
		deps: Deps{
			Billing: BillingDeps{
				BatchGetBillingOrders: func(_ *gorm.DB, orderIDs []string) (map[string]*generationdto.BillingOrderView, error) {
					batchCalls++
					capturedIDs = append([]string(nil), orderIDs...)
					out := make(map[string]*generationdto.BillingOrderView, len(orderIDs))
					for _, id := range orderIDs {
						out[id] = &generationdto.BillingOrderView{ID: id, Status: "settled", ProviderRequestID: "req-" + id}
					}
					return out, nil
				},
				GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
					singleCalls++
					return &generationdto.BillingOrderView{ID: orderID}, nil
				},
			},
		},
	}

	tasks := make([]generationdto.Task, 0, 22)
	for i := 0; i < 20; i++ {
		tasks = append(tasks, generationdto.Task{
			ID:             fmt.Sprintf("task-%d", i),
			BillingOrderID: fmt.Sprintf("ord-%d", i%10),
			Status:         "succeeded",
		})
	}
	tasks = append(tasks, generationdto.Task{ID: "task-empty-1", BillingOrderID: "  "})
	tasks = append(tasks, generationdto.Task{ID: "task-empty-2"})

	summaries := svc.TaskSummariesForOutput(tasks)
	if len(summaries) != len(tasks) {
		t.Fatalf("len(summaries)=%d want=%d", len(summaries), len(tasks))
	}
	if batchCalls != 1 {
		t.Fatalf("expected single batch billing lookup, got %d", batchCalls)
	}
	if singleCalls != 0 {
		t.Fatalf("expected zero per-task GetBillingOrder calls, got %d", singleCalls)
	}
	if len(capturedIDs) != 10 {
		t.Fatalf("expected 10 deduplicated order IDs, got %d (%v)", len(capturedIDs), capturedIDs)
	}
	if summaries[0].ProviderRequestID != "req-ord-0" {
		t.Fatalf("expected billing order projection attached, got %+v", summaries[0])
	}
}

func TestTaskSummariesForOutputFallsBackWhenBatchUnset(t *testing.T) {
	singleCalls := 0
	svc := Service{
		deps: Deps{
			Billing: BillingDeps{
				GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
					singleCalls++
					return &generationdto.BillingOrderView{ID: orderID, ProviderRequestID: "fallback-" + orderID}, nil
				},
			},
		},
	}
	tasks := []generationdto.Task{
		{ID: "t1", BillingOrderID: "ord-1"},
		{ID: "t2", BillingOrderID: "ord-1"},
		{ID: "t3", BillingOrderID: "ord-2"},
	}
	summaries := svc.TaskSummariesForOutput(tasks)
	if singleCalls != 2 {
		t.Fatalf("expected 2 deduplicated fallback calls, got %d", singleCalls)
	}
	if summaries[0].ProviderRequestID != "fallback-ord-1" || summaries[2].ProviderRequestID != "fallback-ord-2" {
		t.Fatalf("unexpected fallback summaries: %+v", summaries)
	}
}

func TestRegisterGenerationAssetsUsesBatchReadyResources(t *testing.T) {
	batchCalls := 0
	singleCalls := 0
	savedAssets := 0
	var capturedIDs []string
	store := openTestStore(t)
	svc := Service{
		deps: Deps{
			Storage: StorageDeps{
				BatchGetReadyResources: func(tx *gorm.DB, userID string, resourceIDs []string) (map[string]generationdto.ReadyResource, error) {
					if tx == nil {
						t.Fatal("expected non-nil transaction in BatchGetReadyResources")
					}
					batchCalls++
					capturedIDs = append([]string(nil), resourceIDs...)
					out := make(map[string]generationdto.ReadyResource, len(resourceIDs))
					for _, id := range resourceIDs {
						out[id] = generationdto.ReadyResource{
							ID:         id,
							URL:        "/api/resources/" + id + "/file",
							StorageKey: "resource:" + id,
							MimeType:   "image/png",
							Size:       1024,
							Width:      512,
							Height:     512,
						}
					}
					return out, nil
				},
				GetReadyResource: func(_ *gorm.DB, userID, resourceID string) (generationdto.ReadyResource, error) {
					singleCalls++
					return generationdto.ReadyResource{ID: resourceID}, nil
				},
				SaveGenerationAsset: func(tx *gorm.DB, userID, assetID, kind, title, url string, payload map[string]any) error {
					if tx == nil {
						t.Fatal("expected non-nil transaction in SaveGenerationAsset")
					}
					savedAssets++
					return nil
				},
			},
		},
	}

	task := &generationdto.Task{ID: "task-multi", UserID: "u1", Type: "image"}
	result := map[string]any{
		"media": []any{
			map[string]any{"mediaType": "image", "storageKey": "resource:res-1"},
			map[string]any{"mediaType": "image", "storageKey": "resource:res-2"},
			map[string]any{"mediaType": "image", "storageKey": "resource:res-3"},
			map[string]any{"mediaType": "image", "storageKey": "resource:res-1"},
		},
	}
	if err := svc.registerGenerationAssets(store, task, result); err != nil {
		t.Fatalf("registerGenerationAssets failed: %v", err)
	}
	if batchCalls != 1 {
		t.Fatalf("expected 1 batch ready resource lookup, got %d", batchCalls)
	}
	if singleCalls != 0 {
		t.Fatalf("expected 0 single GetReadyResource calls, got %d", singleCalls)
	}
	if len(capturedIDs) != 3 {
		t.Fatalf("expected 3 deduplicated resource IDs, got %v", capturedIDs)
	}
	if savedAssets != 4 {
		t.Fatalf("expected 4 saved assets, got %d", savedAssets)
	}
}
