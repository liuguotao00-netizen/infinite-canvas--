package application

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	pricevalue "mfncanvas/internal/shared/pricing"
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

func TestMatchCapabilityAndPreflightNormalizesRatioForPixelModelWithDisabledResolution(t *testing.T) {
	enabled := true
	disabled := false
	base := channelssvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-1")
	pixelValues := []string{"auto", "1024x1024", "1824x1024", "1024x1824", "1360x1024", "1024x1360", "2048x2048", "2880x2880"}
	anyPixelValues := make([]any, len(pixelValues))
	for i, v := range pixelValues {
		anyPixelValues[i] = v
	}
	profile := &channelssvc.ModelCapabilityConfig{
		Version: 1,
		Image: &channelssvc.ImageCapabilityConfig{
			MaxOutputs: 4,
			Size: channelssvc.ImageSizeConfig{
				Parameter: "size",
				Values:    pixelValues,
				Default:   "auto",
				Presets:   base.Image.Size.Presets,
			},
			Parameters: []channelssvc.ImageProtocolParameter{
				{
					Name:     "size",
					Label:    "画面尺寸",
					Type:     "string",
					Encoding: "pixels",
					Pricing:  true,
					Values:   anyPixelValues,
					Default:  "auto",
					Enabled:  &enabled,
				},
				{
					Name:    "imageResolution",
					Label:   "图片分辨率",
					Type:    "string",
					Values:  []any{"auto", "1k", "2k", "4k"},
					Default: "auto",
					Enabled: &disabled,
				},
			},
		},
	}

	spec, err := channelssvc.CapabilitySpecFromModelCapabilityConfig(profile, "image")
	if err != nil {
		t.Fatalf("CapabilitySpecFromModelCapabilityConfig: %v", err)
	}

	for _, tc := range []struct {
		ratio    string
		wantSize string
	}{
		{ratio: "1:1", wantSize: "1024x1024"},
		{ratio: "9:16", wantSize: "1024x1824"},
		{ratio: "16:9", wantSize: "1824x1024"},
		{ratio: "3:4", wantSize: "1024x1360"},
	} {
		match := MatchCapability(spec, channelssvc.ModelRequestIntent{
			Capability: "image",
			Options:    map[string]any{"size": tc.ratio},
		})
		if !match.Matched {
			t.Fatalf("MatchCapability(%q) failed unexpectedly: %#v", tc.ratio, match)
		}

		res, selected := channelssvc.PreflightMediaCandidates("image", map[string]any{
			"mode": "image",
			"size": tc.ratio,
		}, []channelssvc.AgentMediaCandidate{
			{
				Selection:     channelssvc.AgentMediaModelSelection{Kind: "channel", ChannelID: "ch-1", ModelKey: "gpt-image-1"},
				Model:         "gpt-image-1",
				ChannelID:     "ch-1",
				Capability:    "image",
				Available:     true,
				ChannelConfig: profile,
			},
		}, MatchCapability)
		if res["ok"] != true || selected == nil {
			t.Fatalf("PreflightMediaCandidates(%q) with MatchCapability failed: %#v", tc.ratio, res)
		}
		norm, _ := res["normalized"].(map[string]any)
		if norm["size"] != tc.wantSize {
			t.Fatalf("PreflightMediaCandidates(%q) normalized.size = %#v, want %q", tc.ratio, norm["size"], tc.wantSize)
		}
	}

	// 验证 eligibleLogicalRoutes 选路自动兼容同一逻辑模型下的像素编码线路（含像素 selector 价档匹配）。
	productSpec := channelssvc.CapabilitySpec{
		Version:    1,
		Capability: "image",
		Options: map[string]channelssvc.OptionConstraint{
			"size": {Values: []any{"1:1", "9:16", "16:9", "3:4"}},
		},
		ImageSize: &channelssvc.CapabilityImageSize{
			Parameter: "aspect_ratio",
			Presets:   base.Image.Size.Presets,
		},
	}
	pixelTier := channelsdto.ChannelModelPriceTier{
		ID: "tier-px-916", BillingMode: "fixed_request", SelectorJSON: `{"size":"1024x1824"}`,
		UnitPriceMicrocredits: 2_000_000, PriceConfigured: true, Enabled: true,
		CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 1_000_000},
	}
	pixelRoute := channelssvc.CachedLogicalRoute{
		Route:          channelsdto.LogicalModelRoute{ID: "r-pixel", ChannelModelID: "cm-pixel", Enabled: true, Priority: 100, Weight: 100},
		CapabilitySpec: spec,
		ChannelModel:   channelsdto.ChannelModel{ID: "cm-pixel", ChannelID: "ch-1", ModelKey: "gpt-image-1", Capability: "image", Enabled: true, PriceTiers: []channelsdto.ChannelModelPriceTier{pixelTier}},
	}
	svc := mustNewTestService(t, nil, Deps{})
	access := UserGroupAccess{UserID: "u1", AllChannels: true}
	ratioIntent := channelssvc.ResolveModelRequestIntent(productSpec, channelssvc.ModelRequestIntent{
		Capability: "image",
		Options:    map[string]any{"size": "9:16"},
	}, nil)
	eligible := svc.eligibleLogicalRoutes(access, []channelssvc.CachedLogicalRoute{pixelRoute}, ratioIntent, "channel", nil)
	if len(eligible) != 1 || eligible[0].Route.ID != "r-pixel" {
		t.Fatalf("expected pixel route eligible for ratio 9:16 intent, got %+v", eligible)
	}
}
