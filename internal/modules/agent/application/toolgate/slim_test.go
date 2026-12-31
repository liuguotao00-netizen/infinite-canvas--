package toolgate

import (
	"encoding/json"
	"reflect"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/toolcatalog"
)

var top15HeavyToolsForSlimTest = []string{
	"generate_media_batch",
	"knowledge_search",
	"place_anchor_card",
	"upsert_character_card_node",
	"generate_video",
	"canvas_inspect_image",
	"upsert_product_card_node",
	"bridge_submit_job",
	"image_annotation_render",
	"image_text_detect",
	"generate_audio",
	"media_batch_control",
	"anchor_card_search",
	"generate_image",
	"edit_image",
}

func openAIToolsForNames(names []string) []map[string]any {
	defs, _ := Evaluate(toolcatalog.RuntimeContext{
		EnableVideoAnalysis:   true,
		MemoryEnabled:         true,
		SupportsVision:        true,
		HasAvailableSkills:    true,
		HasAvailableKnowledge: true,
		LocalBridgeAvailable:  true,
	}, agentdto.ToolPolicy{Revision: 1})
	byName := make(map[string]toolcatalog.Definition, len(defs))
	for _, def := range defs {
		byName[def.Name] = def
	}
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		def, ok := byName[name]
		if !ok {
			continue
		}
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

func TestSlimToolDescriptionPassThroughForOtherTools(t *testing.T) {
	orig := "获取画布整体概览与节点计数"
	if got := SlimToolDescription("get_canvas_summary", orig); got != orig {
		t.Fatalf("expected non-top15 tool description unchanged, got %q", got)
	}
	for _, name := range top15HeavyToolsForSlimTest {
		def, ok := toolcatalog.Lookup(name)
		if !ok {
			t.Fatalf("missing toolcatalog spec for %s", name)
		}
		slim := SlimToolDescription(name, def.Description)
		if slim == "" || len(slim) >= len(def.Description) {
			t.Fatalf("expected %s slim description to be non-empty and shorter than full (%d vs %d)", name, len(slim), len(def.Description))
		}
	}
}

func TestSlimStepToolsTop15SavingsAndZeroConstraintLoss(t *testing.T) {
	items := openAIToolsForNames(top15HeavyToolsForSlimTest)
	if len(items) != len(top15HeavyToolsForSlimTest) {
		t.Fatalf("expected %d top15 tools, got %d", len(top15HeavyToolsForSlimTest), len(items))
	}
	// 记录入参原始 JSON 快照，验证 SlimStepTools 绝不修改入参原切片或嵌套结构。
	beforeRaw, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("marshal before failed: %v", err)
	}

	slimmed := SlimStepTools(items)
	afterInputRaw, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("marshal input after failed: %v", err)
	}
	if string(beforeRaw) != string(afterInputRaw) {
		t.Fatal("SlimStepTools must not mutate input slice or nested maps")
	}

	afterRaw, err := json.Marshal(slimmed)
	if err != nil {
		t.Fatalf("marshal slimmed failed: %v", err)
	}
	// Top 15 压缩率应显著：至少减少 35% 字节。
	savedPct := float64(len(beforeRaw)-len(afterRaw)) * 100 / float64(len(beforeRaw))
	t.Logf("Top 15 slim wire bytes: before=%d after=%d saved=%.1f%%", len(beforeRaw), len(afterRaw), savedPct)
	if savedPct < 35.0 {
		t.Fatalf("expected >=35%% byte reduction on Top 15 tools, got %.1f%% (before=%d after=%d)", savedPct, len(beforeRaw), len(afterRaw))
	}

	// 逐工具递归校验所有结构与校验约束零丢失。
	for i := range items {
		origFn := items[i]["function"].(map[string]any)
		slimFn := slimmed[i]["function"].(map[string]any)
		name, _ := origFn["name"].(string)
		if slimFn["name"] != origFn["name"] {
			t.Fatalf("tool name mismatch at %d: %v vs %v", i, slimFn["name"], origFn["name"])
		}
		origParams, _ := origFn["parameters"].(map[string]any)
		slimParams, _ := slimFn["parameters"].(map[string]any)
		assertSchemaConstraintsPreserved(t, name, origParams, slimParams)
	}
}

var constraintKeys = []string{
	"type", "enum", "required",
	"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum",
	"minItems", "maxItems", "minLength", "maxLength",
	"additionalProperties", "pattern", "format", "const", "default",
}

func assertSchemaConstraintsPreserved(t *testing.T, path string, orig, slim map[string]any) {
	t.Helper()
	if orig == nil {
		return
	}
	if slim == nil {
		t.Fatalf("%s: slim schema became nil", path)
	}
	for _, key := range constraintKeys {
		origVal, hasOrig := orig[key]
		slimVal, hasSlim := slim[key]
		if hasOrig != hasSlim {
			t.Fatalf("%s.%s presence changed: orig=%v slim=%v", path, key, hasOrig, hasSlim)
		}
		if hasOrig && !reflect.DeepEqual(origVal, slimVal) {
			t.Fatalf("%s.%s mutated: orig=%#v slim=%#v", path, key, origVal, slimVal)
		}
	}
	if origProps, ok := orig["properties"].(map[string]any); ok {
		slimProps, ok := slim["properties"].(map[string]any)
		if !ok || len(slimProps) != len(origProps) {
			t.Fatalf("%s.properties count mismatch: orig=%d slim=%d", path, len(origProps), len(slimProps))
		}
		for propName, propVal := range origProps {
			origProp, _ := propVal.(map[string]any)
			slimProp, _ := slimProps[propName].(map[string]any)
			assertSchemaConstraintsPreserved(t, path+".properties."+propName, origProp, slimProp)
		}
	}
	if origItems, ok := orig["items"].(map[string]any); ok {
		slimItems, _ := slim["items"].(map[string]any)
		assertSchemaConstraintsPreserved(t, path+".items", origItems, slimItems)
	}
}
