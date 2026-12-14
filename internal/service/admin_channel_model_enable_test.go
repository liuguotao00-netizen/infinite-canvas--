package service

import (
	"encoding/json"
	"testing"

	"mfncanvas/internal/model"
)

func TestAdminSaveChannelModelRejectsEnableWithoutPrice(t *testing.T) {
	// 纯输入校验：无价档启用必须失败（不触库）。
	input := AdminChannelModelSaveInput{
		Capability: "image",
		Protocol:   "openai-images",
		Enabled:    true,
		CapabilityConfig: json.RawMessage(`{
			"version":1,
			"image":{"size":{"values":["1024x1024"]},"parameters":[]}
		}`),
		PriceTiers: nil,
	}
	if !input.Enabled {
		t.Fatal("fixture")
	}
	priceConfigured := false
	for _, tier := range input.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			priceConfigured = true
		}
	}
	if priceConfigured {
		t.Fatal("fixture should have no configured tiers")
	}
	if err := assertChannelModelReadyToEnable(model.ChannelModel{
		Capability: input.Capability, Protocol: "openai-images", PriceConfigured: false,
		CapabilityConfigJSON: string(input.CapabilityConfig),
	}); err == nil {
		t.Fatal("expected enable gate failure without price")
	}
}
