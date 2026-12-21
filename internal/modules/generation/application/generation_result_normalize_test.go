package application

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	"testing"
)

func TestNormalizeGenerationResultBuildsMediaAndDropsScatter(t *testing.T) {
	store := openTestStore(t)
	svc := testService(t, store)

	task := &generationdto.Task{ID: "task-n1", Type: "canvas_image", UserID: "user-1"}
	result, err := svc.normalizeGenerationResult(store, task, map[string]any{
		"url":        "https://example.com/a.png",
		"image_urls": []any{"https://example.com/a.png", "https://example.com/b.png"},
		"bytes":      1200,
		"mimeType":   "image/png",
		"width":      1920,
		"height":     1080,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "image" {
		t.Fatalf("mode=%v", result["mode"])
	}
	for _, key := range []string{"url", "image_urls", "bytes", "mimeType", "width", "height"} {
		if _, ok := result[key]; ok {
			t.Fatalf("root %s must be absent", key)
		}
	}
	media, _ := result["media"].([]any)
	if len(media) != 2 {
		t.Fatalf("media=%#v", media)
	}
	first, _ := media[0].(map[string]any)
	if first["mediaType"] != "image" || first["dataUrl"] != "https://example.com/a.png" {
		t.Fatalf("first=%#v", first)
	}
	if first["width"] != 1920 || first["height"] != 1080 {
		t.Fatalf("specs=%#v", first)
	}
	for _, key := range []string{"images", "video", "audio", "audios"} {
		if _, ok := result[key]; ok {
			t.Fatalf("named projection %s must be absent: %#v", key, result[key])
		}
	}
}

func TestTaskOutputsFromMediaOnly(t *testing.T) {
	result := map[string]any{
		"mode": "image",
		"media": []any{
			map[string]any{"mediaType": "image", "dataUrl": "/api/resources/a/file", "storageKey": "resource:a", "width": 10, "height": 10},
		},
		"url": "https://legacy.example/should-ignore.png",
	}
	outputs := taskOutputsFromResult("canvas_image", result)
	if len(outputs) != 1 {
		t.Fatalf("outputs=%#v", outputs)
	}
	if outputs[0].ProviderArtifactRef != "resource:a" {
		t.Fatalf("ref=%q", outputs[0].ProviderArtifactRef)
	}
	if outputs[0].MaterializedAssetId != "" {
		t.Fatalf("assetId=%q", outputs[0].MaterializedAssetId)
	}
}
