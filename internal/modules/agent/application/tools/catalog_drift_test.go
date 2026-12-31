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
	if !reflect.DeepEqual(readSkill.Conditions, []toolcatalog.ConditionKey{toolcatalog.ConditionSkillPoolAvailable}) {
		t.Fatalf("read_skill_file 运行条件错误: %+v", readSkill.Conditions)
	}
	skillSearch := byName["skill_search"]
	if !reflect.DeepEqual(skillSearch.Conditions, []toolcatalog.ConditionKey{toolcatalog.ConditionSkillPoolAvailable}) {
		t.Fatalf("skill_search 运行条件错误: %+v", skillSearch.Conditions)
	}
	knowledgeSearch := byName["knowledge_search"]
	if !reflect.DeepEqual(knowledgeSearch.Conditions, []toolcatalog.ConditionKey{toolcatalog.ConditionKnowledgeAvailable}) {
		t.Fatalf("knowledge_search 运行条件错误: %+v", knowledgeSearch.Conditions)
	}
	if analyze.Available(toolcatalog.RuntimeContext{}) || !analyze.Available(toolcatalog.RuntimeContext{EnableVideoAnalysis: true}) {
		t.Fatal("视频分析运行条件判定错误")
	}
	if readSkill.Available(toolcatalog.RuntimeContext{}) || !readSkill.Available(toolcatalog.RuntimeContext{HasAvailableSkills: true}) {
		t.Fatal("read_skill_file 技能池运行条件判定错误")
	}
	if skillSearch.Available(toolcatalog.RuntimeContext{}) || !skillSearch.Available(toolcatalog.RuntimeContext{HasAvailableSkills: true}) {
		t.Fatal("skill_search 技能池运行条件判定错误")
	}
	if knowledgeSearch.Available(toolcatalog.RuntimeContext{}) || !knowledgeSearch.Available(toolcatalog.RuntimeContext{HasAvailableKnowledge: true}) {
		t.Fatal("knowledge_search 知识库运行条件判定错误")
	}
	inspect := byName["canvas_inspect_image"]
	if !reflect.DeepEqual(inspect.Conditions, []toolcatalog.ConditionKey{toolcatalog.ConditionVisionModel}) {
		t.Fatalf("canvas_inspect_image 运行条件错误: %+v", inspect.Conditions)
	}
	if inspect.Available(toolcatalog.RuntimeContext{}) || !inspect.Available(toolcatalog.RuntimeContext{SupportsVision: true}) {
		t.Fatal("视觉模型运行条件判定错误")
	}
	bridgeConditional := map[string]bool{
		"bridge_list_devices":      true,
		"bridge_list_capabilities": true,
		"bridge_submit_job":        true,
		"bridge_get_job":           true,
		"bridge_cancel_job":        true,
	}
	for name := range bridgeConditional {
		def := byName[name]
		if !reflect.DeepEqual(def.Conditions, []toolcatalog.ConditionKey{toolcatalog.ConditionLocalBridgeAvailable}) {
			t.Fatalf("%s 运行条件错误: %+v", name, def.Conditions)
		}
		if def.Available(toolcatalog.RuntimeContext{}) || !def.Available(toolcatalog.RuntimeContext{LocalBridgeAvailable: true}) {
			t.Fatalf("%s 本地连接运行条件判定错误", name)
		}
	}
	for _, definition := range definitions {
		if definition.Name == "analyze_video" || definition.Name == "read_skill_file" || definition.Name == "skill_search" || definition.Name == "knowledge_search" || definition.Name == "memory_update" || definition.Name == "memory_search" || definition.Name == "canvas_inspect_image" || bridgeConditional[definition.Name] {
			continue
		}
		if len(definition.Conditions) != 0 || !definition.Available(toolcatalog.RuntimeContext{}) {
			t.Fatalf("无条件工具不应带条件: %s", definition.Name)
		}
	}
}
