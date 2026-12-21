package application

import (
	channelssvc "mfncanvas/internal/modules/channels/service"
	"testing"
)

func TestMatchCapabilityAlignedWithIntentOptions(t *testing.T) {
	spec := channelssvc.CapabilitySpec{
		Version:    1,
		Capability: "image",
		Operations: []string{"generations"},
		Inputs:     map[string]channelssvc.InputConstraint{"image": {Min: 0, Max: 4}},
		Options: map[string]channelssvc.OptionConstraint{
			"size": {Values: []any{"1024x1024", "1536x1024"}},
		},
	}
	intent := channelssvc.ModelRequestIntent{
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
