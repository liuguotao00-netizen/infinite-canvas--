package application

import (
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

func TestSkillPromptEmbeddedRoutingAndSelection(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	project := agentdto.CanvasProjectSnapshot{ID: "p1", Title: "画布"}
	run := &agentdto.AgentRun{ID: "r1", UserID: "u1"}

	state := &runState{Prompt: "帮我写一个宣传片剧本", AgentState: map[string]any{"phase": "intake"}}
	prompt := svc.buildSkillPrompt(t.Context(), run, state, project)
	if !strings.Contains(prompt, "画布创作 Agent 公共执行手册") {
		t.Fatal("缺少嵌入的 CORE Skill")
	}
	if !strings.Contains(prompt, "总创作流程 Skill") || !strings.Contains(prompt, "剧情与剧本 Skill") {
		t.Fatalf("内置 Skill 意图路由缺失: %s", kernel.TruncateRunes(prompt, 200))
	}

	ports.Skills.(*fakeSkills).skills = []agentdto.SkillContent{{ID: "skill-1", Name: "用户 Skill", Source: "system", Content: "自定义 Skill 内容"}}
	state.SelectedSkills = []agentdto.SkillSelection{{ID: "skill-1", Source: "system"}}
	selectedPrompt := svc.buildSkillPrompt(t.Context(), run, state, project)
	if !strings.Contains(selectedPrompt, "自定义 Skill 内容") {
		t.Fatal("用户所选 Skill 内容未注入")
	}
	if strings.Contains(selectedPrompt, "总创作流程 Skill") {
		t.Fatal("使用所选 Skill 时不应加载内置创作流程路由")
	}
}
