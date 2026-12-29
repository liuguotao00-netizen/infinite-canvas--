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

func channelsdtoModelFor4KTest() channelsdto.ChannelModel {
	return channelsdto.ChannelModel{
		Capability: "video",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{ID: "tier-480p", Enabled: true, PriceConfigured: true, SelectorJSON: `{"vquality":"480p"}`},
			{ID: "tier-720p", Enabled: true, PriceConfigured: true, SelectorJSON: `{"vquality":"720p"}`},
			{ID: "tier-4k", Enabled: true, PriceConfigured: true, SelectorJSON: `{"vquality":"4k"}`},
		},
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

func TestSkuSelectorForIntentVideoOperations(t *testing.T) {
	cases := []struct {
		name   string
		intent ModelRequestIntent
		wantOp string
	}{
		{
			name:   "unspecified operation with reference video derives reference_to_video",
			intent: ModelRequestIntent{Capability: "video", Inputs: map[string]int{"video": 1}},
			wantOp: "reference_to_video",
		},
		{
			name:   "explicit reference_to_video with reference video preserved",
			intent: ModelRequestIntent{Capability: "video", Operation: "reference_to_video", Inputs: map[string]int{"video": 1}},
			wantOp: "reference_to_video",
		},
		{
			name:   "explicit reference_to_video with single reference image preserved",
			intent: ModelRequestIntent{Capability: "video", Operation: "reference_to_video", Inputs: map[string]int{"image": 1}},
			wantOp: "reference_to_video",
		},
		{
			name:   "explicit extend with reference video preserved",
			intent: ModelRequestIntent{Capability: "video", Operation: "extend", Inputs: map[string]int{"video": 1}},
			wantOp: "extend",
		},
		{
			name:   "explicit enhance with reference video preserved",
			intent: ModelRequestIntent{Capability: "video", Operation: "enhance", Inputs: map[string]int{"video": 1}},
			wantOp: "enhance",
		},
		{
			name:   "explicit depth with reference video preserved",
			intent: ModelRequestIntent{Capability: "video", Operation: "depth", Inputs: map[string]int{"video": 1}},
			wantOp: "depth",
		},
		{
			name:   "unspecified operation with single image derives image_to_video",
			intent: ModelRequestIntent{Capability: "video", Inputs: map[string]int{"image": 1}},
			wantOp: "image_to_video",
		},
		{
			name:   "unspecified operation with more than two images derives reference_to_video",
			intent: ModelRequestIntent{Capability: "video", Inputs: map[string]int{"image": 3}},
			wantOp: "reference_to_video",
		},
		{
			name:   "unspecified operation with reference audio derives audio_to_video",
			intent: ModelRequestIntent{Capability: "video", Inputs: map[string]int{"audio": 1}},
			wantOp: "audio_to_video",
		},
		{
			name:   "explicit text_to_video without inputs preserved",
			intent: ModelRequestIntent{Capability: "video", Operation: "text_to_video"},
			wantOp: "text_to_video",
		},
		{
			name:   "unspecified operation without inputs leaves wildcard empty",
			intent: ModelRequestIntent{Capability: "video"},
			wantOp: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := skuSelectorForIntent(tc.intent)
			if got["operation"] != tc.wantOp {
				t.Fatalf("skuSelectorForIntent(%+v)[operation] = %q, want %q", tc.intent, got["operation"], tc.wantOp)
			}
		})
	}

	// 验证渠道模型按标准操作名（reference_to_video / extend / image_to_video）精准匹配价档，绝不再回退废弃操作名。
	cm := channelsdto.ChannelModel{
		Capability: "video",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{ID: "tier-ref", Enabled: true, PriceConfigured: true, SelectorJSON: `{"operation":"reference_to_video","vquality":"720p"}`},
			{ID: "tier-extend", Enabled: true, PriceConfigured: true, SelectorJSON: `{"operation":"extend","vquality":"720p"}`},
			{ID: "tier-i2v", Enabled: true, PriceConfigured: true, SelectorJSON: `{"operation":"image_to_video","vquality":"720p"}`},
		},
	}
	if tier := ChannelModelPriceTierForIntent(cm, ModelRequestIntent{
		Capability: "video", Inputs: map[string]int{"video": 1}, Options: map[string]any{"vquality": "720p"},
	}); tier == nil || tier.ID != "tier-ref" {
		t.Fatalf("video input without operation should match tier-ref, got %#v", tier)
	}
	if tier := ChannelModelPriceTierForIntent(cm, ModelRequestIntent{
		Capability: "video", Operation: "extend", Inputs: map[string]int{"video": 1}, Options: map[string]any{"vquality": "720p"},
	}); tier == nil || tier.ID != "tier-extend" {
		t.Fatalf("extend with video input should match tier-extend, got %#v", tier)
	}
	if tier := ChannelModelPriceTierForIntent(cm, ModelRequestIntent{
		Capability: "video", Operation: "reference_to_video", Inputs: map[string]int{"image": 1}, Options: map[string]any{"vquality": "720p"},
	}); tier == nil || tier.ID != "tier-ref" {
		t.Fatalf("reference_to_video with image input should match tier-ref, got %#v", tier)
	}
}

func TestAudioOperationPriceTierMatchAndFallback(t *testing.T) {
	// 1. 仅配置 voice_design 专属价档 + 默认通用价档时：
	//    voice_design 命中专属价档，voice_clone 与 text_to_speech 优雅回退默认通用价档。
	cmPartial := channelsdto.ChannelModel{
		Capability: "audio",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{ID: "tier-audio-default", Enabled: true, PriceConfigured: true, SelectorJSON: `{}`},
			{ID: "tier-voice-design", Enabled: true, PriceConfigured: true, SelectorJSON: `{"operation":"voice_design"}`},
		},
	}
	if tier := ChannelModelPriceTierForIntent(cmPartial, ModelRequestIntent{
		Capability: "audio", Operation: "voice_design",
	}); tier == nil || tier.ID != "tier-voice-design" {
		t.Fatalf("voice_design should match dedicated tier, got %#v", tier)
	}
	if tier := ChannelModelPriceTierForIntent(cmPartial, ModelRequestIntent{
		Capability: "audio", Operation: "voice_clone",
	}); tier == nil || tier.ID != "tier-audio-default" {
		t.Fatalf("voice_clone without dedicated tier should fallback to default tier, got %#v", tier)
	}
	if tier := ChannelModelPriceTierForIntent(cmPartial, ModelRequestIntent{
		Capability: "audio", Operation: "text_to_speech",
	}); tier == nil || tier.ID != "tier-audio-default" {
		t.Fatalf("text_to_speech should fallback to default tier, got %#v", tier)
	}

	// 2. 同时配置 voice_design 与 voice_clone 专属价档时各自精准命中、互不串档。
	cmFull := channelsdto.ChannelModel{
		Capability: "audio",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{ID: "tier-audio-default", Enabled: true, PriceConfigured: true, SelectorJSON: `{}`},
			{ID: "tier-voice-design", Enabled: true, PriceConfigured: true, SelectorJSON: `{"operation":"voice_design"}`},
			{ID: "tier-voice-clone", Enabled: true, PriceConfigured: true, SelectorJSON: `{"operation":"voice_clone"}`},
		},
	}
	if tier := ChannelModelPriceTierForIntent(cmFull, ModelRequestIntent{
		Capability: "audio", Operation: "voice_clone",
	}); tier == nil || tier.ID != "tier-voice-clone" {
		t.Fatalf("voice_clone should match dedicated clone tier, got %#v", tier)
	}
}
