package service

import (
	"testing"

	"mfncanvas/internal/model"
)

func TestModelRequestIntentFromTaskInputImageCount(t *testing.T) {
	intent := ModelRequestIntentFromTaskInput(map[string]any{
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

func TestMatchCapabilityAlignedWithIntentOptions(t *testing.T) {
	spec := CapabilitySpec{
		Version:    1,
		Capability: "image",
		Operations: []string{"generations"},
		Inputs:     map[string]InputConstraint{"image": {Min: 0, Max: 4}},
		Options: map[string]OptionConstraint{
			"size": {Values: []any{"1024x1024", "1536x1024"}},
		},
	}
	intent := ModelRequestIntent{
		Capability: "image",
		Operation:  "generations",
		Inputs:     map[string]int{"image": 1},
		Options:    map[string]any{"size": "1024x1024"},
	}
	if got := MatchCapability(spec, intent); !got.Matched {
		t.Fatalf("expected match: %#v", got)
	}
	intent.Options["size"] = "999x999"
	if got := MatchCapability(spec, intent); got.Matched {
		t.Fatalf("expected mismatch: %#v", got)
	}
}

func TestPublicTaskStatusSucceededMapsCompleted(t *testing.T) {
	if got := publicTaskStatus(model.TaskStatusSucceeded); got != "completed" {
		t.Fatalf("got=%s", got)
	}
}
