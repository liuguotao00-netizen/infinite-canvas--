package service

import (
	"encoding/json"
	"testing"

	"mfncanvas/internal/generation"
)

func TestCapabilitySpecWithRoutePresetsMergesImageParameters(t *testing.T) {
	raw, err := json.Marshal(generation.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2"))
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := normalizeCapabilityConfigForSave("image", "openai-image", "gpt-image-2", raw)
	if err != nil {
		t.Fatal(err)
	}
	config, err := generation.DecodeModelCapabilityConfig(normalized)
	if err != nil {
		t.Fatal(err)
	}
	route, err := CapabilitySpecFromModelCapabilityConfig(config, "image")
	if err != nil {
		t.Fatal(err)
	}
	product := CapabilitySpec{Version: 1, Capability: "image", ImageParameters: nil}
	got := capabilitySpecWithRoutePresets(product, []CapabilitySpec{route})
	if len(got.ImageParameters) == 0 {
		t.Fatal("expected merged imageParameters")
	}
	if _, ok := got.Options["size"]; !ok {
		t.Fatal("expected size option from parameters")
	}
}
