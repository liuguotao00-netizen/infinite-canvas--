package mediainspect

import (
	"context"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestInspectCanvasImagesSupportsAnchorCards(t *testing.T) {
	canvas := &stubCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-1",
			Nodes: []map[string]any{
				{
					"id": "char-1", "type": "character", "title": "林晚",
					"metadata": map[string]any{
						"status": "idle",
						"characterCard": map[string]any{
							"name":             "林晚",
							"selectedOutfitId": "outfit-1",
							"outfits": []any{
								map[string]any{"id": "outfit-1", "label": "日常", "storageKey": "resource:res-char-1"},
							},
						},
					},
				},
				{
					"id": "prod-1", "type": "product", "title": "保温杯",
					"metadata": map[string]any{
						"status": "idle",
						"productCard": map[string]any{
							"name":           "保温杯",
							"activeImageIds": []any{"img-1"},
							"images": []any{
								map[string]any{"id": "img-1", "angle": "cutout", "storageKey": "resource:res-prod-1"},
							},
						},
					},
				},
			},
		},
	}
	prepare := &stubPreparePort{
		meta: agentdto.ResourceMeta{
			ID: "res-char-1", MimeType: "image/png", Status: "ready", Width: 1024, Height: 1024, Bytes: 4096,
		},
	}
	preparer := &ImagePreparer{Canvas: canvas, Prepare: prepare}
	res, staged, err := preparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
		UserID: "u1", ProjectID: "proj-1",
		NodeIDs: []string{"char-1", "prod-1"},
		Purpose: "检查角色与商品主视觉",
		Model:   agentdto.ResolvedModelInfo{SupportsImages: true, MaxImages: 4},
	})
	if err != nil || res["ok"] != true {
		t.Fatalf("InspectCanvasImages failed for anchor cards: err=%v res=%+v", err, res)
	}
	if len(staged) != 2 || staged[0].StorageKey != "resource:res-char-1" || staged[1].StorageKey != "resource:res-prod-1" {
		t.Fatalf("unexpected staged inspections: %+v", staged)
	}
}

func TestProductCardMultiActiveImagesReportsCountAndNote(t *testing.T) {
	canvas := &stubCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "proj-multi",
			Nodes: []map[string]any{
				{
					"id": "prod-multi", "type": "product", "title": "降噪耳机",
					"metadata": map[string]any{
						"status": "idle",
						"productCard": map[string]any{
							"name":           "降噪耳机",
							"activeImageIds": []any{"img-1", "img-2", "img-3"},
							"images": []any{
								map[string]any{"id": "img-1", "angle": "front", "storageKey": "resource:res-p1"},
								map[string]any{"id": "img-2", "angle": "side", "storageKey": "resource:res-p2"},
								map[string]any{"id": "img-3", "angle": "detail", "storageKey": "resource:res-p3"},
							},
						},
					},
				},
			},
		},
	}
	prepare := &stubPreparePort{
		meta: agentdto.ResourceMeta{
			ID: "res-p1", MimeType: "image/png", Status: "ready", Width: 800, Height: 800, Bytes: 2048,
		},
	}
	preparer := &ImagePreparer{Canvas: canvas, Prepare: prepare}

	inspectRes, _, err := preparer.InspectCanvasImages(context.Background(), agentdto.ImageInspectRequest{
		UserID: "u1", ProjectID: "proj-multi",
		NodeIDs: []string{"prod-multi"},
		Purpose: "检查商品主图",
		Model:   agentdto.ResolvedModelInfo{SupportsImages: true, MaxImages: 4},
	})
	if err != nil || inspectRes["ok"] != true {
		t.Fatalf("InspectCanvasImages failed: err=%v res=%+v", err, inspectRes)
	}
	if inspectRes["activeImageCount"] != 3 || inspectRes["multiImageNote"] == nil {
		t.Fatalf("expected activeImageCount=3 and multiImageNote in inspect receipt, got %+v", inspectRes)
	}

	detectRes, err := preparer.PrepareImageTextDetect(context.Background(), agentdto.ImageTextDetectRequest{
		UserID: "u1", ProjectID: "proj-multi", NodeID: "prod-multi",
	})
	if err != nil || detectRes["ok"] != true {
		t.Fatalf("PrepareImageTextDetect failed: err=%v res=%+v", err, detectRes)
	}
	if detectRes["activeImageCount"] != 3 || detectRes["multiImageNote"] == nil {
		t.Fatalf("expected activeImageCount=3 and multiImageNote in text detect receipt, got %+v", detectRes)
	}
}
