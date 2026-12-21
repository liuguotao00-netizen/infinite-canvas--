package application

import (
	channelssvc "mfncanvas/internal/modules/channels/service"
	"testing"
)

func TestMatchCapabilityRejectsWrongCapability(t *testing.T) {
	spec := channelssvc.CapabilitySpec{Version: 1, Capability: "image", Operations: []string{"generations"}}
	got := MatchCapability(spec, channelssvc.ModelRequestIntent{Capability: "video", Operation: "generations"})
	if got.Matched {
		t.Fatalf("expected mismatch: %#v", got)
	}
}

func TestMatchCapabilityAcceptsImageDefaults(t *testing.T) {
	spec := channelssvc.CapabilitySpec{
		Version:    1,
		Capability: "image",
		Operations: []string{"generations"},
		Options: map[string]channelssvc.OptionConstraint{
			"size": {Values: []any{"1024x1024", "1536x1024"}},
		},
	}
	got := MatchCapability(spec, channelssvc.ModelRequestIntent{
		Capability: "image",
		Operation:  "generations",
		Options:    map[string]any{"size": "1024x1024"},
	})
	if !got.Matched {
		t.Fatalf("expected match: %#v", got)
	}
}

func TestMatchCapabilityRejectsOutOfRangeOption(t *testing.T) {
	spec := channelssvc.CapabilitySpec{
		Version:    1,
		Capability: "image",
		Options: map[string]channelssvc.OptionConstraint{
			"size": {Values: []any{"1024x1024"}},
		},
	}
	got := MatchCapability(spec, channelssvc.ModelRequestIntent{
		Capability: "image",
		Options:    map[string]any{"size": "2048x2048"},
	})
	if got.Matched {
		t.Fatalf("expected option mismatch: %#v", got)
	}
}
