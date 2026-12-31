package service

import (
	"math"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestRunStateTransitions(t *testing.T) {
	if !CanTransition(agentdto.RunStatusQueued, agentdto.RunStatusRunning) {
		t.Fatal("queued -> running 必须合法")
	}
	if !CanTransition(agentdto.RunStatusRunning, agentdto.RunStatusCancelled) {
		t.Fatal("running -> cancelled 必须合法")
	}
	if CanTransition(agentdto.RunStatusCompleted, agentdto.RunStatusRunning) {
		t.Fatal("终态不可再迁移")
	}
	if !IsTerminalStatus(agentdto.RunStatusCompleted) || IsActiveStatus(agentdto.RunStatusCompleted) {
		t.Fatal("终态判断错误")
	}
}

func TestToolPolicyAndReadCache(t *testing.T) {
	if !IsMediaTool("generate_video") || !IsWriteTool("create_text_node") || IsWriteTool("get_node") {
		t.Fatal("工具分类错误")
	}
	if !IsPrepareTool("canvas_inspect_image") || !IsVisionTool("canvas_inspect_image") || !IsPrepareTool("image_text_detect") || !IsPrepareTool("image_annotation_render") || IsWriteTool("canvas_inspect_image") || IsMediaTool("canvas_inspect_image") {
		t.Fatal("KindPrepare 准备类工具分类错误")
	}
	if AllowedToolCount != 49 {
		t.Fatalf("工具白名单数量应为 49，实际 %d", AllowedToolCount)
	}
	cache := NewReadCache()
	args := map[string]any{"nodeId": "n1"}
	result := map[string]any{"ok": true, "node": map[string]any{"id": "n1"}}
	cache.Record("get_node", args, result)
	replayed, ok := cache.Replay("get_node", args)
	if !ok || replayed["ok"] != true {
		t.Fatal("只读缓存应命中")
	}
	for i := 0; i < 5; i++ {
		cache.Record("get_node", args, result)
	}
	if !cache.ConsumeHideReadTools() {
		t.Fatal("重复读取后应触发隐藏只读工具")
	}
}

func TestThinkingLevelResolutionAndRetryClassification(t *testing.T) {
	if got := ResolveThinkingLevel("high", "medium", []string{"off", "low", "medium", "high"}, true); got != "high" {
		t.Fatalf("期望 high，实际 %s", got)
	}
	if got := ResolveThinkingLevel("xhigh", "medium", []string{"off", "low", "medium", "high"}, true); got != "medium" {
		t.Fatalf("不支持档位应回退默认值，实际 %s", got)
	}
	if got := ResolveThinkingLevel("high", "medium", nil, false); got != "off" {
		t.Fatalf("无 thinking 模型应固定 off，实际 %s", got)
	}
	if !RetryableModelError("step_timeout", false, "timeout") || !ThinkingFallbackError("empty_output", "") {
		t.Fatal("重试分类错误")
	}
}

func TestBudgetParameterUnifiedSemantics(t *testing.T) {
	// 1. maxCredits 必填且严格 > 0 且 <= 1_000_000（最多 6 位小数）。
	for _, invalid := range []float64{0, -1, -0.000001, math.NaN(), math.Inf(1), math.Inf(-1), 1_000_000.1, 1.1234567} {
		if _, err := NormalizeMaxCredits(invalid); err == nil {
			t.Fatalf("非法 maxCredits=%v 必须拒绝", invalid)
		}
	}
	for _, valid := range []float64{1, 200, 0.25, 1_000_000} {
		got, err := NormalizeMaxCredits(valid)
		if err != nil || got != valid {
			t.Fatalf("合法 maxCredits=%v 失败: got=%v err=%v", valid, got, err)
		}
	}

	// 2. maxSteps: 0 表示不限制步数（执行期受安全硬上限 9999 保护），正数夹到 9999，负数拒绝。
	if got, err := NormalizeMaxSteps(0); err != nil || got != 0 {
		t.Fatalf("maxSteps=0 应保留 0 表示不限制: got=%d err=%v", got, err)
	}
	if got, err := NormalizeMaxSteps(-1); err == nil || got != 0 {
		t.Fatalf("负数 maxSteps 必须拒绝: got=%d err=%v", got, err)
	}
	if got, err := NormalizeMaxSteps(20_000); err != nil || got != MaxAllowedSteps {
		t.Fatalf("超大 maxSteps 应夹到 %d: got=%d err=%v", MaxAllowedSteps, got, err)
	}
	if got := EffectiveMaxSteps(0, 0); got != MaxAllowedSteps {
		t.Fatalf("EffectiveMaxSteps(0, 0) 应返回安全硬上限 %d，实际 %d", MaxAllowedSteps, got)
	}
	if got := EffectiveMaxSteps(0, 50); got != MaxAllowedSteps {
		t.Fatalf("EffectiveMaxSteps(0, 50) 不得把 0 偷换为 50，实际 %d", got)
	}
	if got := EffectiveMaxSteps(30, 0); got != 30 {
		t.Fatalf("EffectiveMaxSteps(30, 0) = %d", got)
	}
	if got := EffectiveMaxSteps(-3, 25); got != 25 {
		t.Fatalf("EffectiveMaxSteps(-3, 25) = %d", got)
	}

	// 3. CreateRunRequest 规范化：拒绝 maxCredits <= 0，保留 0 表示不限制的三个可选上限。
	zeroCreditsReq := agentdto.CreateRunRequest{
		ProjectID: "p1", ConversationID: "c1", Prompt: "hello", IdempotencyKey: "idem-1",
		MaxCredits: 0,
	}
	if err := NormalizeCreateRequest(&zeroCreditsReq); err == nil {
		t.Fatal("CreateRunRequest 缺少正数 maxCredits 必须拒绝")
	}
	validReq := agentdto.CreateRunRequest{
		ProjectID: "p1", ConversationID: "c1", Prompt: "hello", IdempotencyKey: "idem-2",
		MaxCredits: DefaultMaxCredits, MaxSteps: 0, MaxGenerationTasks: 0, MaxVideoSeconds: 0,
	}
	if err := NormalizeCreateRequest(&validReq); err != nil {
		t.Fatalf("合法 CreateRunRequest 应通过: %v", err)
	}
	if validReq.MaxCredits != 200 || validReq.MaxSteps != 0 || validReq.MaxGenerationTasks != 0 || validReq.MaxVideoSeconds != 0 {
		t.Fatalf("规范化后预算字段异常: %+v", validReq)
	}
}

func TestComposePromptWithAnchorBlockIdempotent(t *testing.T) {
	anchor := "【角色锚点】红衣剑客，黑色长发"
	raw := "站在竹林深处拔剑"
	once := ComposePromptWithAnchorBlock(raw, anchor)
	twice := ComposePromptWithAnchorBlock(once, anchor)
	if once != anchor+"\n\n"+raw {
		t.Fatalf("首次拼接结果异常: %q", once)
	}
	if twice != once {
		t.Fatalf("二次拼接必须幂等防重: once=%q twice=%q", once, twice)
	}
}
