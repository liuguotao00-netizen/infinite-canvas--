package service

import (
	channelssvc "mfncanvas/internal/modules/channels/service"
	"testing"
)

func TestModelRequestIntentFromTaskInputImageCount(t *testing.T) {
	intent := channelssvc.ModelRequestIntentFromTaskInput(map[string]any{
		"mode":              "image",
		"referenceImages":   []any{"a", "b"},
		"capabilityOptions": map[string]any{"size": "1024x1024", "count": "2"},
	}, "canvas_image", "generations")
	if intent.Capability != "image" {
		t.Fatalf("capability=%s", intent.Capability)
	}
	if intent.Inputs["image"] != 2 {
		t.Fatalf("inputs=%v", intent.Inputs)
	}
	if intent.Options["size"] != "1024x1024" {
		t.Fatalf("options=%v", intent.Options)
	}
}
