package service

import (
	"testing"

	"mfncanvas/internal/model"
)

func TestMatchSKUSelectorExactAndWildcard(t *testing.T) {
	requested := map[string]string{"imageResolution": "1k", "size": "1024x1024"}
	matched, score := matchSKUSelector(map[string]string{"imageResolution": "1k", "size": "1024x1024"}, requested)
	if !matched || score != 2 {
		t.Fatalf("exact match = %v score %d", matched, score)
	}
	matched, _ = matchSKUSelector(map[string]string{"imageResolution": "1k", "size": "1024x1024"}, map[string]string{"size": "1024x1024"})
	if matched {
		t.Fatal("missing imageResolution must not match a keyed tier")
	}
	matched, score = matchSKUSelector(map[string]string{}, requested)
	if !matched || score != 0 {
		t.Fatalf("empty selector should match as wildcard, got %v %d", matched, score)
	}
	matched, _ = matchSKUSelector(map[string]string{"imageResolution": "*"}, requested)
	if !matched {
		t.Fatal("* selector should match")
	}
}

func TestMatchSKUSelectorRejects15kFallback(t *testing.T) {
	matched, _ := matchSKUSelector(map[string]string{"imageResolution": "1k"}, map[string]string{"imageResolution": "1.5k"})
	if matched {
		t.Fatal("1.5k must not fall back to 1k")
	}
}

func TestImageResolutionTierForSize(t *testing.T) {
	if got := imageResolutionTierForSize(1024, 1024); got != "1k" {
		t.Fatalf("1024x1024 = %s", got)
	}
	if got := imageResolutionTierForSize(1536, 1536); got != "2k" {
		t.Fatalf("1536x1536 should archive to 2k, got %s", got)
	}
}

func TestPriceTierProviderModelKeyField(t *testing.T) {
	tier := model.ChannelModelPriceTier{ProviderModelKey: "gpt-image-2"}
	if firstNonEmpty(tier.ProviderModelKey, "fallback") != "gpt-image-2" {
		t.Fatal("price tier providerModelKey must win")
	}
}

func TestChannelModelPriceTierForIntentPinsExactSKU(t *testing.T) {
	channel := model.ChannelModel{
		PriceTiers: []model.ChannelModelPriceTier{
			{ID: "tier-1k", Enabled: true, PriceConfigured: true, SelectorJSON: `{"imageResolution":"1k","size":"1024x1024"}`},
			{ID: "tier-2k", Enabled: true, PriceConfigured: true, SelectorJSON: `{"imageResolution":"2k","size":"1024x1024"}`},
		},
	}
	intent := ModelRequestIntent{Capability: "image", Options: map[string]any{"imageResolution": "1k", "size": "1024x1024"}}
	tier := channelModelPriceTierForIntent(channel, intent)
	if tier == nil || tier.ID != "tier-1k" {
		t.Fatalf("got %#v", tier)
	}
	missing := channelModelPriceTierForIntent(channel, ModelRequestIntent{Capability: "image", Options: map[string]any{"size": "1024x1024"}})
	if missing != nil {
		t.Fatalf("missing imageResolution should fail closed, got %s", missing.ID)
	}
}
