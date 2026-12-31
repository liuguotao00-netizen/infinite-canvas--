package toolcatalog

import (
	"reflect"
	"testing"
)

func TestCatalogLoadsCanonicalSpecs(t *testing.T) {
	if Count() != ExpectedToolCount {
		t.Fatalf("工具数量应为 %d，实际 %d", ExpectedToolCount, Count())
	}
	names := Names()
	if len(names) != ExpectedToolCount || !isSorted(names) {
		t.Fatalf("工具名称应数量正确且稳定排序: %v", names)
	}
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			t.Fatalf("重复工具: %s", name)
		}
		seen[name] = true
		definition, ok := Lookup(name)
		if !ok {
			t.Fatalf("Lookup 失败: %s", name)
		}
		if definition.Description == "" || definition.Domain == "" || definition.Risk == "" || definition.InputSchema == nil {
			t.Fatalf("工具定义不完整: %+v", definition)
		}
	}
}

func TestCatalogConditionsAreStructured(t *testing.T) {
	analyze, _ := Lookup("analyze_video")
	if !reflect.DeepEqual(analyze.Conditions, []ConditionKey{ConditionVideoAnalysis}) {
		t.Fatalf("analyze_video 条件错误: %+v", analyze.Conditions)
	}
	if details := ConditionDetails(analyze); len(details) != 1 || details[0].Key != ConditionVideoAnalysis || details[0].Description == "" || details[0].Source != "run_context" {
		t.Fatalf("analyze_video 条件元数据错误: %+v", details)
	}
	skillFile, _ := Lookup("read_skill_file")
	if !reflect.DeepEqual(skillFile.Conditions, []ConditionKey{ConditionSkillPoolAvailable}) {
		t.Fatalf("read_skill_file 条件错误: %+v", skillFile.Conditions)
	}
	skillSearch, _ := Lookup("skill_search")
	if !reflect.DeepEqual(skillSearch.Conditions, []ConditionKey{ConditionSkillPoolAvailable}) {
		t.Fatalf("skill_search 条件错误: %+v", skillSearch.Conditions)
	}
	if _, ok := ConditionByKey("unknown_condition"); ok {
		t.Fatal("未知条件不应存在")
	}
	inspect, _ := Lookup("canvas_inspect_image")
	if !reflect.DeepEqual(inspect.Conditions, []ConditionKey{ConditionVisionModel}) {
		t.Fatalf("canvas_inspect_image 条件错误: %+v", inspect.Conditions)
	}
	if inspect.Available(RuntimeContext{}) || !inspect.Available(RuntimeContext{SupportsVision: true}) {
		t.Fatal("视觉模型条件判定错误")
	}
	if analyze.Available(RuntimeContext{}) || !analyze.Available(RuntimeContext{EnableVideoAnalysis: true}) {
		t.Fatal("视频分析条件判定错误")
	}
	if skillFile.Available(RuntimeContext{}) || !skillFile.Available(RuntimeContext{HasAvailableSkills: true}) {
		t.Fatal("技能池条件判定错误")
	}
	if skillSearch.Available(RuntimeContext{}) || !skillSearch.Available(RuntimeContext{HasAvailableSkills: true}) {
		t.Fatal("skill_search 技能池条件判定错误")
	}
	for _, bridgeTool := range []string{
		"bridge_list_devices", "bridge_list_capabilities", "bridge_submit_job", "bridge_get_job", "bridge_cancel_job",
	} {
		def, ok := Lookup(bridgeTool)
		if !ok {
			t.Fatalf("缺少工具 %s", bridgeTool)
		}
		if !reflect.DeepEqual(def.Conditions, []ConditionKey{ConditionLocalBridgeAvailable}) {
			t.Fatalf("%s 条件错误: %+v", bridgeTool, def.Conditions)
		}
		if def.Available(RuntimeContext{}) || !def.Available(RuntimeContext{LocalBridgeAvailable: true}) {
			t.Fatalf("%s 本地连接条件判定错误", bridgeTool)
		}
	}
}

func TestEveryToolDeclaresExecutionPolicy(t *testing.T) {
	for _, name := range Names() {
		policy, ok := PolicyFor(name)
		if !ok || len(policy.Environments) == 0 || policy.Scope == "" {
			t.Fatalf("工具 %s 缺少执行策略: %+v", name, policy)
		}
		if policy.ReadOnly && policy.Write {
			t.Fatalf("工具 %s 不能同时标记只读与写入: %+v", name, policy)
		}
		definition, _ := Lookup(name)
		if definition.Domain == "prepare" {
			if !policy.Prepare || policy.ReadOnly || policy.Write || policy.Billing || policy.AlwaysApprove || policy.Undoable {
				t.Fatalf("准备类工具 %s 策略不符合 KindPrepare 约束: %+v", name, policy)
			}
			continue
		}
		if definition.Domain != "control" && policy.ReadOnly == policy.Write {
			t.Fatalf("工具 %s 读写类别必须二选一: %+v", name, policy)
		}
	}
	inspectPolicy, _ := PolicyFor("canvas_inspect_image")
	if !inspectPolicy.Prepare || !inspectPolicy.Vision || inspectPolicy.Write || inspectPolicy.Billing {
		t.Fatalf("canvas_inspect_image 策略应为准备+视觉且非写非计费: %+v", inspectPolicy)
	}
	media, _ := PolicyFor("generate_image")
	if !media.Billing || !media.AlwaysApprove || media.Undoable {
		t.Fatalf("媒体策略应计费、强制审批且不可撤销: %+v", media)
	}
	canvasWrite, _ := PolicyFor("create_text_node")
	if !canvasWrite.Write || !canvasWrite.Undoable || canvasWrite.Billing {
		t.Fatalf("画布写入策略错误: %+v", canvasWrite)
	}
	node, _ := PolicyFor("get_node")
	if !node.ReadOnly || node.CacheScope != "canvas_revision" {
		t.Fatalf("画布读取应绑定画布版本缓存: %+v", node)
	}
	memory, _ := PolicyFor("memory_update")
	if len(memory.Environments) != 1 || memory.Environments[0] != "api" {
		t.Fatalf("记忆工具仅应暴露给 API 运行环境: %+v", memory)
	}
	for _, externalTool := range []string{
		"anchor_card_search", "place_anchor_card", "upsert_character_card_node",
		"upsert_product_card_node", "knowledge_search", "generate_media_batch",
	} {
		pol, ok := PolicyFor(externalTool)
		if !ok || !reflect.DeepEqual(pol.Environments, []string{"api", "external"}) {
			t.Fatalf("工具 %s 必须开放给 api 与 external: %+v", externalTool, pol)
		}
	}
	batchControlPol, _ := PolicyFor("media_batch_control")
	if !reflect.DeepEqual(batchControlPol.Environments, []string{"api"}) {
		t.Fatalf("media_batch_control 仅限内部 API Run 使用，必须收紧为 api: %+v", batchControlPol)
	}
	detectPol, _ := PolicyFor("image_text_detect")
	if !reflect.DeepEqual(detectPol.Environments, []string{"api"}) {
		t.Fatalf("image_text_detect 强依赖 api-only 的 canvas_inspect_image，必须仅限 api: %+v", detectPol)
	}
	for _, bridgeWrite := range []string{"bridge_submit_job", "bridge_cancel_job"} {
		pol, ok := PolicyFor(bridgeWrite)
		if !ok || !pol.Write || pol.Billing || pol.Undoable || !pol.AlwaysApprove || !reflect.DeepEqual(pol.Environments, []string{"cloud"}) {
			t.Fatalf("本地连接写工具 %s 策略不符合约束: %+v", bridgeWrite, pol)
		}
	}
}

func isSorted(values []string) bool {
	for i := 1; i < len(values); i++ {
		if values[i-1] > values[i] {
			return false
		}
	}
	return true
}
