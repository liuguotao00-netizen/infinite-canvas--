package toolgate

import (
	"encoding/json"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/toolcatalog"
)

func allOpenAIToolsForSurfaceTest(ctx toolcatalog.RuntimeContext) []map[string]any {
	defs, _ := Evaluate(ctx, agentdto.ToolPolicy{Revision: 1})
	out := make([]map[string]any, 0, len(defs))
	for _, def := range defs {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        def.Name,
				"description": def.Description,
				"parameters":  def.InputSchema,
			},
		})
	}
	return out
}

func wireBytes(items []map[string]any) int {
	raw, _ := json.Marshal(items)
	return len(raw)
}

func hasTool(items []map[string]any, target string) bool {
	for _, item := range items {
		if ToolNameFromOpenAIItem(item) == target {
			return true
		}
	}
	return false
}

func TestSelectStepToolsBlankCanvasSavings(t *testing.T) {
	all := allOpenAIToolsForSurfaceTest(toolcatalog.RuntimeContext{
		EnableVideoAnalysis: true,
		SupportsVision:      true,
		MemoryEnabled:       true,
	})
	signals := BuildSurfaceSignalsFromCanvas(
		nil, nil, "request_approval", "你好，帮我构思一段咖啡品牌广告文案", false, false, false, false, nil,
	)
	pruned := SelectStepTools(all, signals)
	before := wireBytes(all)
	after := wireBytes(pruned)
	if after*100 >= before*50 {
		t.Fatalf("expected blank canvas pruning to cut >=50%% schema bytes, before=%d after=%d", before, after)
	}
	for _, omitted := range []string{
		"generate_media_batch", "media_batch_control",
		"upsert_character_card_node", "upsert_product_card_node",
		"edit_image", "canvas_inspect_image", "image_annotation_render", "image_text_detect",
		"generate_video", "analyze_video", "generate_audio",
		"get_upstream_nodes", "delete_connection", "agent_profile_read",
	} {
		if hasTool(pruned, omitted) {
			t.Fatalf("expected %s to be pruned on blank text-only canvas", omitted)
		}
	}
	for _, kept := range []string{"get_canvas_summary", "create_text_node", "generate_image", "present_choices"} {
		if !hasTool(pruned, kept) {
			t.Fatalf("expected core tool %s to remain visible", kept)
		}
	}
}

func TestSelectStepToolsReadOnlyDropsAllWritesAndBilling(t *testing.T) {
	all := allOpenAIToolsForSurfaceTest(toolcatalog.RuntimeContext{
		EnableVideoAnalysis: true,
		SupportsVision:      true,
		MemoryEnabled:       true,
	})
	signals := BuildSurfaceSignalsFromCanvas(
		[]map[string]any{{"id": "v1", "type": "video"}},
		[]map[string]any{{"id": "c1"}},
		"read_only", "帮我批量生成角色视频", true, true, true, true, nil,
	)
	pruned := SelectStepTools(all, signals)
	for _, item := range pruned {
		name := ToolNameFromOpenAIItem(item)
		policy, ok := toolcatalog.PolicyFor(name)
		if !ok {
			continue
		}
		if policy.Write || policy.Billing {
			t.Fatalf("read_only session must not expose write/billing tool %s", name)
		}
	}
	if !hasTool(pruned, "analyze_video") || !hasTool(pruned, "get_upstream_nodes") || !hasTool(pruned, "agent_profile_read") {
		t.Fatalf("read_only session should keep relevant read/vision tools")
	}
}

func TestSelectStepToolsDynamicSliceActivationAndStickyUsedTools(t *testing.T) {
	all := allOpenAIToolsForSurfaceTest(toolcatalog.RuntimeContext{
		EnableVideoAnalysis: true,
		SupportsVision:      true,
		MemoryEnabled:       true,
	})
	signals := BuildSurfaceSignalsFromCanvas(
		[]map[string]any{{"id": "img1", "type": "image"}, {"id": "ch1", "type": "character"}},
		nil,
		"auto", "帮我批量生成 4 张电商套图并做视频配音", false, false, false, false,
		map[string]bool{"delete_node": true},
	)
	pruned := SelectStepTools(all, signals)
	for _, expected := range []string{
		"upsert_character_card_node", "upsert_product_card_node", "anchor_card_search",
		"edit_image", "canvas_inspect_image", "image_text_detect",
		"generate_media_batch", "generate_video", "generate_audio",
		"delete_node", // 来自 UsedToolNames 粘性保留
	} {
		if !hasTool(pruned, expected) {
			t.Fatalf("expected %s to be activated", expected)
		}
	}
	if hasTool(pruned, "media_batch_control") {
		t.Fatalf("media_batch_control should stay hidden when no batch has been started")
	}
	if hasTool(pruned, "analyze_video") {
		t.Fatalf("analyze_video should stay hidden when canvas has no video node")
	}
}
