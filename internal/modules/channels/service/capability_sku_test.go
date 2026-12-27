package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"testing"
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

func TestMatchSKUSelectorDoesNotFallback15kToAdjacentTier(t *testing.T) {
	if matched, _ := matchSKUSelector(map[string]string{"imageResolution": "1k"}, map[string]string{"imageResolution": "1.5k"}); matched {
		t.Fatal("1.5k must not match 1k tier")
	}
	if matched, _ := matchSKUSelector(map[string]string{"imageResolution": "2k"}, map[string]string{"imageResolution": "1.5k"}); matched {
		t.Fatal("1.5k must not match 2k tier")
	}
	if matched, score := matchSKUSelector(map[string]string{"imageResolution": "1.5k"}, map[string]string{"imageResolution": "1.5k"}); !matched || score != 1 {
		t.Fatalf("1.5k exact match = %v score %d", matched, score)
	}
}

func TestImageResolutionTierSelectorAdmissionMatch(t *testing.T) {
	tier := channelsdto.ChannelModelPriceTier{SelectorJSON: `{"operation":"text_to_image","imageResolution":"2k","quality":"max"}`, Enabled: true, PriceConfigured: true}
	tierSel := skuSelectorForTier(&tier)
	req := skuSelectorForIntent(ModelRequestIntent{Capability: "image", Options: map[string]any{"imageResolution": "2k", "quality": "max", "size": "1:1"}})
	matched, score := matchSKUSelector(tierSel, req)
	if !matched || score < 2 {
		t.Fatalf("tier=%#v requested=%#v matched=%v score=%d", tierSel, req, matched, score)
	}
}

func TestSkuSelectorForTierEmptyDoesNotSynthesize(t *testing.T) {
	hydrated := channelsdto.ChannelModelPriceTier{SelectorJSON: `{"vquality":"720p","videoSeconds":"10"}`, Resolution: "*", VideoSeconds: 0}
	channelsdto.HydrateChannelModelPriceTier(&hydrated)
	if hydrated.Resolution != "*" || hydrated.VideoSeconds != 0 {
		t.Fatalf("hydrate must not backfill legacy columns, resolution=%q seconds=%d", hydrated.Resolution, hydrated.VideoSeconds)
	}
	if hydrated.Selector["vquality"] != "720p" || hydrated.Selector["videoSeconds"] != "10" {
		t.Fatalf("hydrate selector = %#v", hydrated.Selector)
	}

	tier := channelsdto.ChannelModelPriceTier{SelectorJSON: "{}", Resolution: "720p", VideoSeconds: 10}
	selector := skuSelectorForTier(&tier)
	if len(selector) != 0 || selector["vquality"] != "" || selector["videoSeconds"] != "" {
		t.Fatalf("empty selector must stay empty, got %#v", selector)
	}
	qualityTier := channelsdto.ChannelModelPriceTier{SelectorJSON: `{"quality":"2k"}`}
	qualitySelector := skuSelectorForTier(&qualityTier)
	if qualitySelector["quality"] != "2k" || qualitySelector["resolution"] != "" {
		t.Fatalf("quality must not be rewritten into resolution, got %#v", qualitySelector)
	}
}

func TestChannelModelPriceTierForIntentPinsExactSKU(t *testing.T) {
	channel := channelsdto.ChannelModel{
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{ID: "tier-1k", Enabled: true, PriceConfigured: true, SelectorJSON: `{"imageResolution":"1k","size":"1024x1024"}`},
			{ID: "tier-2k", Enabled: true, PriceConfigured: true, SelectorJSON: `{"imageResolution":"2k","size":"1024x1024"}`},
		},
	}
	intent := ModelRequestIntent{Capability: "image", Options: map[string]any{"imageResolution": "1k", "size": "1024x1024"}}
	tier := ChannelModelPriceTierForIntent(channel, intent)
	if tier == nil || tier.ID != "tier-1k" {
		t.Fatalf("got %#v", tier)
	}
	missing := ChannelModelPriceTierForIntent(channel, ModelRequestIntent{Capability: "image", Options: map[string]any{"size": "1024x1024"}})
	if missing != nil {
		t.Fatalf("missing imageResolution should fail closed, got %s", missing.ID)
	}
}
