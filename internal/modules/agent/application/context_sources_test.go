package application

import (
	"encoding/json"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func TestPromptSectionsPreserveExactTextAndUserReferenceAttribution(t *testing.T) {
	state := &runState{
		Prompt: "帮我制作短片",
		References: []agentdto.Reference{
			{ID: "n1", Title: "参考图", Label: "主视觉"},
		},
		SelectedSkills: []agentdto.SkillSelection{{ID: "s1", Name: "用户 Skill", Source: "system"}},
	}
	run := &agentdto.AgentRun{ID: "r1", UserID: "u1"}
	sections := buildUserPromptSections(run, state, "画布")
	expected := "帮我制作短片\n\n本次引用：主视觉 → 节点 n1（参考图）\n本条消息引用的 Skill：用户 Skill。用户已通过输入框选择并激活以上 Skill，正文已在系统指令中提供。"
	if joinPromptSections(sections) != expected {
		t.Fatalf("用户提示文本被改变:\n%s", joinPromptSections(sections))
	}
	spans := promptSectionSpans(sections)
	raw := []json.RawMessage{
		json.RawMessage(`{"role":"user","content":"历史消息"}`),
		json.RawMessage(`{"role":"assistant","content":"旧回复"}`),
		json.RawMessage(`{"role":"user","content":` + mustJSON(t, expected) + `}`),
	}
	messages, sources := convertPiMessagesSourced(raw, &runState{UserPromptSections: spans})
	if len(messages) != 3 || len(sources) != 3 {
		t.Fatalf("转换消息数量错误: %d/%d", len(messages), len(sources))
	}
	lastSections := sources[2].Sections
	if len(lastSections) < 2 || lastSections[0].Category != agentservice.ContextCategoryConversation || lastSections[1].Category != agentservice.ContextCategoryCanvasContext {
		t.Fatalf("本轮用户引用未拆分为对话与画布上下文: %+v", lastSections)
	}
	// 恢复消息不扣上轮引用，保持对话归属。
	resumeRaw := []json.RawMessage{
		json.RawMessage(`{"role":"custom","content":"等待调用结果"}`),
		json.RawMessage(`{"role":"user","content":` + mustJSON(t, expected) + `}`),
	}
	// 恢复场景 coordinator 清除本轮引用边界，恢复消息与后续文本保持对话归属。
	_, resumeSources := convertPiMessagesSourced(resumeRaw, &runState{})
	if len(resumeSources) != 2 || len(resumeSources[0].Sections) != 0 || len(resumeSources[1].Sections) != 0 {
		t.Fatalf("恢复场景不得把重组文本当作本轮原始引用: %+v", resumeSources)
	}
}

func TestModelInputEstimateCoversSevenCategoriesAndTrimmingSources(t *testing.T) {
	systemSections := []promptSection{
		{Category: agentservice.ContextCategorySystemPrompt, Text: "系统规则"},
		{Category: agentservice.ContextCategorySkills, Text: "技能正文"},
		{Category: agentservice.ContextCategoryCanvasContext, Text: `{"nodes":[]}`},
	}
	messages := []map[string]any{
		{"role": "user", "content": "历史用户消息" + strings.Repeat("旧", 2000)},
		{"role": "assistant", "content": "历史回复"},
		{"role": "user", "content": "本次对话"},
	}
	sources := []messageSource{
		{Category: agentservice.ContextCategoryConversation},
		{Category: agentservice.ContextCategoryConversation},
		{Category: agentservice.ContextCategoryConversation},
	}
	messages, sources = insertRunContextMessagesSourced(messages, sources, []agentservice.RunContextMessage{{Source: "agent_profile", Content: "偏好内容"}})
	tools := []map[string]any{{"type": "function", "function": map[string]any{"name": "get_node", "description": "读取节点", "parameters": map[string]any{"type": "object"}}}}
	estimate := estimateModelInputUsage(systemSections, messages, sources, tools, "auto", map[string]any{"type": "object"}, agentservice.HeuristicTokenCounter{})
	if !estimate.Available {
		t.Fatal("估算应可用")
	}
	present := map[string]bool{}
	var sum int64
	for _, entry := range estimate.Breakdown {
		present[entry.Key] = true
		sum += entry.Tokens
		if entry.Tokens <= 0 {
			t.Fatalf("分类应包含正数: %+v", entry)
		}
	}
	for _, key := range agentservice.ContextUsageCategoryOrder() {
		if !present[key] {
			t.Fatalf("缺少分类 %s: %+v", key, estimate.Breakdown)
		}
	}
	if sum != estimate.Tokens {
		t.Fatalf("分类合计与总量不一致: %d vs %d", sum, estimate.Tokens)
	}

	// 裁剪返回原索引映射：丢弃旧轮次后保留前缀来源，缩短回执只按替换后的 Token 计量。
	fixedTokens := agentservice.EstimateFixedContextTokens(agentservice.HeuristicTokenCounter{}, joinPromptSections(systemSections), tools, "auto", map[string]any{"type": "object"})
	trimmed, kept, ok := agentservice.TrimContextWindowMapped(messages, fixedTokens, 1200, 200, agentservice.HeuristicTokenCounter{})
	if !ok {
		t.Fatal("应能丢弃旧完整轮次后适配窗口")
	}
	if len(trimmed) >= len(messages) || len(kept) != len(trimmed) {
		t.Fatalf("裁剪映射错误: trimmed=%d kept=%d", len(trimmed), len(kept))
	}
	trimmedSources := remapMessageSources(sources, kept, len(trimmed))
	trimmedEstimate := estimateModelInputUsage(systemSections, trimmed, trimmedSources, tools, "auto", map[string]any{"type": "object"}, agentservice.HeuristicTokenCounter{})
	if !trimmedEstimate.Available || trimmedEstimate.Tokens >= estimate.Tokens {
		t.Fatalf("裁剪后估算应减少: full=%d trimmed=%d", estimate.Tokens, trimmedEstimate.Tokens)
	}

	// 历史修复映射保留原索引，新生成占位回执归对话。
	repaired, indexMap := agentservice.RepairToolHistoryWithSourceMap(messages, map[string]agentservice.ToolReceipt{
		"c1": {CallID: "c1", Name: "get_node", Status: "pending", ResultJSON: `{"code":"waiting_approval"}`},
	})
	if len(repaired) != len(indexMap) {
		t.Fatalf("修复映射长度不一致")
	}
	for index, original := range indexMap {
		if original >= len(sources) && original != -1 {
			t.Fatalf("修复映射越界: %d -> %d", index, original)
		}
	}
}

func mustJSON(t *testing.T, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
