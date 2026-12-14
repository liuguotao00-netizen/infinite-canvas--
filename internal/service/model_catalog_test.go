package service

import (
	"testing"

	"mfncanvas/internal/model"
)

func TestSanitizePublicChannelModelRequiresContract(t *testing.T) {
	_, err := sanitizePublicChannelModel("", &model.ChannelModel{
		ModelKey: "img-1", Capability: "image", Protocol: "openai-images",
		PriceTiers: []model.ChannelModelPriceTier{{ID: "t1", Enabled: true, PriceConfigured: true, UnitPriceMicrocredits: 1000}},
	})
	if err == nil {
		t.Fatal("expected missing capability config to fail")
	}
}

func TestSanitizePublicChannelModelAudioWithoutContract(t *testing.T) {
	item, err := sanitizePublicChannelModel("", &model.ChannelModel{
		ID: "m1", ModelKey: "tts-1", Capability: "audio", Protocol: "openai-audio", DisplayName: "TTS",
		PriceTiers: []model.ChannelModelPriceTier{{ID: "t1", Enabled: true, PriceConfigured: true, UnitPriceMicrocredits: 1000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !item.Available || item.CapabilityConfig != nil {
		t.Fatalf("unexpected audio public model: %#v", item)
	}
}

func TestSanitizePublicChannelModelOmitsUnpriced(t *testing.T) {
	item, err := sanitizePublicChannelModel("", &model.ChannelModel{
		ID: "m1", ModelKey: "img-1", Capability: "image", Protocol: "openai-images",
		CapabilityConfigJSON: `{"version":1,"image":{"size":{"values":["1024x1024"]}}}`,
		PriceTiers:           []model.ChannelModelPriceTier{{ID: "t1", Enabled: true, PriceConfigured: false}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Available {
		t.Fatal("model without valid tiers must not be available")
	}
}
