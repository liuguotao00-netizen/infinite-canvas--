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

func TestMatchSKUSelectorAllows15kFallback(t *testing.T) {
	matched, _ := matchSKUSelector(map[string]string{"imageResolution": "1k"}, map[string]string{"imageResolution": "1.5k"})
	if !matched {
		t.Fatal("1.5k should match 1k tier per yingce")
	}
	matched, _ = matchSKUSelector(map[string]string{"imageResolution": "2k"}, map[string]string{"imageResolution": "1.5k"})
	if !matched {
		t.Fatal("1.5k should match 2k tier per yingce")
	}
}

func TestImageResolutionTierSelectorAdmissionMatch(t *testing.T) {
	tier := model.ChannelModelPriceTier{SelectorJSON: `{"operation":"text_to_image","imageResolution":"2k","quality":"max"}`, Enabled: true, PriceConfigured: true}
	tierSel := skuSelectorForTier(&tier)
	req := skuSelectorForIntent(ModelRequestIntent{Capability: "image", Options: map[string]any{"imageResolution": "2k", "quality": "max", "size": "1:1"}})
	matched, score := matchSKUSelector(tierSel, req)
	if !matched || score < 2 {
		t.Fatalf("tier=%#v requested=%#v matched=%v score=%d", tierSel, req, matched, score)
	}
}

func TestSkuSelectorForTierEmptyDoesNotSynthesize(t *testing.T) {
	hydrated := model.ChannelModelPriceTier{SelectorJSON: `{"vquality":"720p","videoSeconds":"10"}`, Resolution: "*", VideoSeconds: 0}
	model.HydrateChannelModelPriceTier(&hydrated)
	if hydrated.Resolution != "*" || hydrated.VideoSeconds != 0 {
		t.Fatalf("hydrate must not backfill legacy columns, resolution=%q seconds=%d", hydrated.Resolution, hydrated.VideoSeconds)
	}
	if hydrated.Selector["vquality"] != "720p" || hydrated.Selector["videoSeconds"] != "10" {
		t.Fatalf("hydrate selector = %#v", hydrated.Selector)
	}

	tier := model.ChannelModelPriceTier{SelectorJSON: "{}", Resolution: "720p", VideoSeconds: 10}
	selector := skuSelectorForTier(&tier)
	if len(selector) != 0 || selector["vquality"] != "" || selector["videoSeconds"] != "" {
		t.Fatalf("empty selector must stay empty, got %#v", selector)
	}
	qualityTier := model.ChannelModelPriceTier{SelectorJSON: `{"quality":"2k"}`}
	qualitySelector := skuSelectorForTier(&qualityTier)
	if qualitySelector["quality"] != "2k" || qualitySelector["resolution"] != "" {
		t.Fatalf("quality must not be rewritten into resolution, got %#v", qualitySelector)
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
