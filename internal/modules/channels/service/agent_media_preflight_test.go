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
