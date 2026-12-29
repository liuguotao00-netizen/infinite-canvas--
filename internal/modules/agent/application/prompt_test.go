package application

import (
	"strings"
	"testing"

	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

func TestSkillPromptEmbeddedRoutingAndSelection(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	project := agentdto.CanvasProjectSnapshot{ID: "p1", Title: "画布"}
	run := &agentdto.AgentRun{ID: "r1", UserID: "u1"}

	state := &runState{Prompt: "帮我写一个宣传片剧本", AgentState: map[string]any{"phase": "intake"}}
	prompt := prompting.JoinPromptSections(svc.buildSystemPromptSections(t.Context(), run, state, project))
	if !strings.Contains(prompt, "画布创作 Agent 公共执行手册") {
		t.Fatal("缺少嵌入的 CORE Skill")
	}
	if !strings.Contains(prompt, "总创作流程 Skill") || !strings.Contains(prompt, "剧情与剧本 Skill") {
		t.Fatalf("内置 Skill 意图路由缺失: %s", kernel.TruncateRunes(prompt, 200))
	}

	pool, err := prompting.BuildFrozenSkillPool([]agentdto.SkillCatalogEntry{{
		ID:          "skill-1",
		Name:        "商业分镜",
		Description: "商业广告分镜方法论",
		Source:      "system",
	}}, "请按 @[skill:skill-1] 拆分镜头", nil)
	if err != nil {
		t.Fatalf("构建冻结技能池失败: %v", err)
	}
	state.SkillPool = pool.Entries
	state.SkillHints = pool.Hints
	selectedPrompt := prompting.JoinPromptSections(svc.buildSystemPromptSections(t.Context(), run, state, project))
	if !strings.Contains(selectedPrompt, "【技能提示】") || !strings.Contains(selectedPrompt, "商业分镜 [skill-1]") {
		t.Fatalf("轻量技能索引提示未注入: %s", selectedPrompt)
	}
	if !strings.Contains(selectedPrompt, "【技能懒加载规则】") || !strings.Contains(selectedPrompt, "skill_search") {
		t.Fatalf("技能懒加载引导规则缺失: %s", selectedPrompt)
	}
	if strings.Contains(selectedPrompt, "总创作流程 Skill") {
		t.Fatal("存在显式技能提示时不应加载内置创作流程路由")
	}
}
