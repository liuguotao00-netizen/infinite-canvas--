package tools

import (
	"encoding/json"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestGeneratedFrontendToolSchemasInSync 校验前端 Codex schema 与统一工具目录规范源无漂移。
func TestGeneratedFrontendToolSchemasInSync(t *testing.T) {
	source, err := os.ReadFile("../prompts/skills/core.md")
	if err != nil {
		t.Fatal(err)
	}
	local, err := os.ReadFile("../../../../../web/src/features/canvas/workspace/agent/skills/core.ts")
	if err != nil {
		t.Fatal(err)
	}
	common, _, ok := strings.Cut(string(source), "## 14. 长期记忆与偏好")
	encoded, _ := json.Marshal(strings.TrimSpace(common))
	if !ok || !strings.Contains(string(local), "export const CORE_SKILL = "+string(encoded)+";") {
		t.Fatal("Codex 核心手册漂移，请重新生成")
	}

	root := filepath.Join("..", "..", "..", "..", "..")
	generatedPath := filepath.Join(root, "web", "src", "features", "canvas", "workspace", "agent", "canvas-agent-tool-schemas.generated.ts")
	raw, err := os.ReadFile(generatedPath)
	if err != nil {
		t.Fatalf("读取生成文件失败（请先执行 go run ./cmd/gen-agent-tool-schemas）: %v", err)
	}
	content := string(raw)
	start := strings.Index(content, "= [")
	end := strings.LastIndex(content, "] as const;")
	if start < 0 || end < 0 || end <= start {
		t.Fatal("生成文件格式无效")
	}
	jsonText := strings.TrimSpace(content[start+2 : end+1])
	var generated []struct {
		Type     string `json:"type"`
		Function struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			Parameters  map[string]any `json:"parameters"`
		} `json:"function"`
	}
	if err := json.Unmarshal([]byte(jsonText), &generated); err != nil {
		t.Fatalf("解析生成文件失败: %v", err)
	}
	schemas, err := FrontendSchemas()
	if err != nil {
		t.Fatal(err)
	}
	if len(generated) != len(schemas) {
		t.Fatalf("前端工具数量漂移：generated=%d specs=%d", len(generated), len(schemas))
	}
	for index, schema := range schemas {
		got := generated[index]
		if got.Type != "function" || got.Function.Name != schema.Name || got.Function.Description != schema.Description {
			t.Fatalf("工具 #%d 元数据漂移: generated=%+v spec=%+v", index, got.Function, schema)
		}
		if !reflect.DeepEqual(got.Function.Parameters, schema.Parameters) {
			t.Fatalf("工具 %s schema 漂移：请重新执行 go run ./cmd/gen-agent-tool-schemas", schema.Name)
		}
	}
}

func TestToolSpecsValid(t *testing.T) {
	specs, err := PiToolSpecs(toolcatalog.RuntimeContext{EnableVideoAnalysis: true, HasAvailableSkills: true, HasAvailableKnowledge: true, MemoryEnabled: true, SupportsVision: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != toolcatalog.ExpectedToolCount {
		t.Fatalf("工具规范数量应为 %d，实际 %d", toolcatalog.ExpectedToolCount, len(specs))
	}
	for _, spec := range specs {
		if spec.Name == "" || spec.Description == "" || spec.Parameters == nil {
			t.Fatalf("工具规范不完整: %+v", spec)
		}
	}
	filtered, err := PiToolSpecs(toolcatalog.RuntimeContext{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, spec := range filtered {
		names[spec.Name] = true
	}
	if names["analyze_video"] || names["read_skill_file"] || names["skill_search"] || names["knowledge_search"] || names["canvas_inspect_image"] {
		t.Fatal("未满足运行条件的工具不应下发")
	}
	if len(filtered) != toolcatalog.ExpectedToolCount-7 {
		t.Fatalf("无条件工具数量错误: %d", len(filtered))
	}
	if names["memory_update"] || names["memory_search"] {
		t.Fatal("未开启长期记忆时不应下发记忆读写工具")
	}
	if !names["agent_profile_read"] || !names["image_text_detect"] || !names["image_annotation_render"] {
		t.Fatal("无条件工具应正常暴露")
	}
	withAll, err := PiToolSpecs(toolcatalog.RuntimeContext{EnableVideoAnalysis: true, HasAvailableSkills: true, HasAvailableKnowledge: true, MemoryEnabled: true, SupportsVision: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(withAll) != toolcatalog.ExpectedToolCount {
		t.Fatalf("条件全部满足时工具数量错误: %d", len(withAll))
	}
	if err := ValidateArguments("analyze_video", map[string]any{"nodeId": "v1", "question": "发生了什么"}); err != nil {
		t.Fatalf("目录内条件工具参数应可校验: %v", err)
	}
	if err := ValidateArguments("get_node", map[string]any{}); err == nil {
		t.Fatal("缺少必填参数应校验失败")
	}
	if err := ValidateArguments("get_node", map[string]any{"nodeId": "n1", "unknown": true}); err == nil {
		t.Fatal("未知参数应校验失败")
	}
	if err := ValidateArguments("get_node", map[string]any{"nodeId": "n1"}); err != nil {
		t.Fatalf("合法参数不应失败: %v", err)
	}
}
