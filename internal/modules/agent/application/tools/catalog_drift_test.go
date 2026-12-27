package tools

import (
	"reflect"
	"sort"
	"testing"

	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
)

func TestServiceWhitelistMatchesCatalog(t *testing.T) {
	names := toolcatalog.Names()
	if len(names) != agentservice.AllowedToolCount || agentservice.AllowedToolCount != toolcatalog.ExpectedToolCount {
		t.Fatalf("工具数量漂移: catalog=%d service=%d", len(names), agentservice.AllowedToolCount)
	}
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	if !reflect.DeepEqual(names, sorted) {
		t.Fatalf("目录顺序必须稳定排序: %v", names)
	}
	for _, name := range names {
		if !agentservice.IsAllowedTool(name) {
			t.Fatalf("目录工具不在白名单: %s", name)
		}
	}
	if agentservice.IsAllowedTool("hack_tool") {
		t.Fatal("未知工具不应在白名单")
	}
}

func TestCatalogSchemasAndConditions(t *testing.T) {
	schemas, err := FrontendSchemas()
	if err != nil {
		t.Fatal(err)
	}
	definitions := toolcatalog.All()
	if len(schemas) != len(definitions) {
		t.Fatalf("schema 数量漂移: %d != %d", len(schemas), len(definitions))
	}
	byName := map[string]toolcatalog.Definition{}
	for _, definition := range definitions {
		byName[definition.Name] = definition
		if definition.Domain == "" || definition.Risk == "" || definition.Description == "" {
			t.Fatalf("目录元数据不完整: %+v", definition)
		}
	}
	analyze := byName["analyze_video"]
	if !reflect.DeepEqual(analyze.Conditions, []toolcatalog.ConditionKey{toolcatalog.ConditionVideoAnalysis}) {
		t.Fatalf("analyze_video 运行条件错误: %+v", analyze.Conditions)
	}
	readSkill := byName["read_skill_file"]
	if !reflect.DeepEqual(readSkill.Conditions, []toolcatalog.ConditionKey{toolcatalog.ConditionSystemSkill}) {
		t.Fatalf("read_skill_file 运行条件错误: %+v", readSkill.Conditions)
	}
	if analyze.Available(toolcatalog.RuntimeContext{}) || !analyze.Available(toolcatalog.RuntimeContext{EnableVideoAnalysis: true}) {
		t.Fatal("视频分析运行条件判定错误")
	}
	if readSkill.Available(toolcatalog.RuntimeContext{}) || !readSkill.Available(toolcatalog.RuntimeContext{HasSystemSkill: true}) {
		t.Fatal("系统技能运行条件判定错误")
	}
	for _, definition := range definitions {
		if definition.Name == "analyze_video" || definition.Name == "read_skill_file" || definition.Name == "memory_update" || definition.Name == "memory_search" {
			continue
		}
		if len(definition.Conditions) != 0 || !definition.Available(toolcatalog.RuntimeContext{}) {
			t.Fatalf("无条件工具不应带条件: %s", definition.Name)
		}
	}
}
