package service

import "testing"

func TestThinkingFromProfileNormalization(t *testing.T) {
	levels, def, ok := ThinkingFromProfile(nil)
	if ok || def != "off" || len(levels) != 1 || levels[0] != "off" {
		t.Fatalf("nil profile = (%v, %q, %v)", levels, def, ok)
	}
	levels, def, ok = ThinkingFromProfile(&ModelCapabilityConfig{
		Text: &TextCapabilityConfig{
			Thinking: &TextThinkingConfig{Mode: "levels", Levels: []string{" Low ", "HIGH", "low"}, Default: "unknown"},
		},
	})
	if !ok || def != "low" || len(levels) != 2 || levels[0] != "low" || levels[1] != "high" {
		t.Fatalf("normalized thinking = (%v, %q, %v)", levels, def, ok)
	}
}

func TestPreflightMediaCandidatesSelectionAndEditImageRule(t *testing.T) {
	candidates := []AgentMediaCandidate{
		{
			Selection: AgentMediaModelSelection{Kind: "logical", LogicalModelID: "lm-unavail"},
			Model:     "unavail", Capability: "image", Available: false,
		},
		{
			Selection: AgentMediaModelSelection{Kind: "channel", ChannelID: "ch-1", ModelKey: "img-1"},
			Model:     "img-1", ChannelID: "ch-1", Capability: "image", Available: true,
		},
	}

	// 未指定模型时优先选择第一个可用候选。
	res, selected := PreflightMediaCandidates("image", map[string]any{"mode": "image", "count": 2}, candidates, nil)
	if res["ok"] != true || selected == nil || selected.Model != "img-1" {
		t.Fatalf("default selection failed: res=%#v selected=%#v", res, selected)
	}

	// edit_image 缺少真实图片来源节点必须拒绝。
	editRes, _ := PreflightMediaCandidates("image", map[string]any{
		"mode": "image", "action": "edit", "sourceTypes": []string{"text"},
	}, candidates, nil)
	if editRes["ok"] != false || editRes["code"] != "image_source_required" {
		t.Fatalf("edit_image without image source must fail: %#v", editRes)
	}

	// logicalModelId 与 channelId 同时提供必须拒绝。
	conflictRes, _ := PreflightMediaCandidates("image", map[string]any{
		"mode": "image", "logicalModelId": "lm-unavail", "channelId": "ch-1", "modelKey": "img-1",
	}, candidates, nil)
	if conflictRes["ok"] != false || conflictRes["code"] != "invalid_model_selection" {
		t.Fatalf("conflicting model selection must fail: %#v", conflictRes)
	}
}

func TestPreflightMediaCandidatesPixelEncodingDisabledResolutionMultiTierPresets(t *testing.T) {
	enabled := true
	disabled := false
	values := []string{
		"auto",
		"1024x1024", "1824x1024", "1024x1824", "1360x1024", "1024x1360",
		"2048x2048", "2752x1536", "1536x2752",
		"2880x2880", "3840x2160", "2160x3840",
	}
	anyVals := make([]any, len(values))
	for i, v := range values {
		anyVals[i] = v
	}
	profile := &ModelCapabilityConfig{
		Version: 1,
		Image: &ImageCapabilityConfig{
			MaxOutputs: 4,
			Size: ImageSizeConfig{
				Parameter: "size",
				Values:    values,
				Default:   "auto",
				Presets:   openAIImageDefaultSizePresets(),
			},
			Parameters: []ImageProtocolParameter{
				{
					Name:     "size",
					Label:    "画面尺寸",
					Type:     "string",
					Encoding: "pixels",
					Values:   anyVals,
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

	spec, err := CapabilitySpecFromModelCapabilityConfig(profile, "image")
	if err != nil {
		t.Fatalf("CapabilitySpecFromModelCapabilityConfig: %v", err)
	}
	if spec.ImageSize == nil || len(spec.ImageSize.Presets) == 0 {
		t.Fatalf("disabled imageResolution with multi-tier presets must NOT clear spec.ImageSize.Presets: %#v", spec.ImageSize)
	}
	if _, hasRes := spec.Options["imageResolution"]; hasRes {
		t.Fatalf("disabled imageResolution must not appear in spec.Options: %#v", spec.Options)
	}

	candidates := []AgentMediaCandidate{
		{
			Selection:     AgentMediaModelSelection{Kind: "channel", ChannelID: "ch-px", ModelKey: "gpt-image-px"},
			Model:         "gpt-image-px",
			ChannelID:     "ch-px",
			Capability:    "image",
			Available:     true,
			ChannelConfig: profile,
		},
	}
	strictMatch := func(s CapabilitySpec, intent ModelRequestIntent) CapabilityMatch {
		intent = NormalizeImageSizeIntent(s, intent)
		for name, val := range intent.Options {
			if InactiveCapabilityOptionValue(name, val) {
				continue
			}
			c, ok := s.Options[name]
			if !ok || !MatchOptionConstraint(name, c, val) {
				return CapabilityMatch{Matched: false, Reasons: []string{"参数 " + CapabilityOptionLabel(name) + "超出支持范围"}}
			}
		}
		return CapabilityMatch{Matched: true}
	}

	for _, tc := range []struct {
		inputSize string
		wantSize  string
	}{
		{inputSize: "1:1", wantSize: "1024x1024"},
		{inputSize: "9:16", wantSize: "1024x1824"},
		{inputSize: "", wantSize: "auto"},
	} {
		in := map[string]any{"mode": "image"}
		if tc.inputSize != "" {
			in["size"] = tc.inputSize
		}
		res, selected := PreflightMediaCandidates("image", in, candidates, strictMatch)
		if res["ok"] != true || selected == nil {
			t.Fatalf("PreflightMediaCandidates(size=%q) failed: %#v", tc.inputSize, res)
		}
		norm, _ := res["normalized"].(map[string]any)
		if got := norm["size"]; got != tc.wantSize {
			t.Fatalf("PreflightMediaCandidates(size=%q) normalized.size = %#v, want %q", tc.inputSize, got, tc.wantSize)
		}
	}
}
