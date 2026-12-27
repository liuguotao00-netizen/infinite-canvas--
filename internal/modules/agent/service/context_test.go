package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTrimContextWindowShortensReadOnlyReceiptsBeforeDroppingTurns(t *testing.T) {
	// 4000 个 ASCII 字符约 1000 tokens，缩短后仅约 30 tokens。
	oldReceipt := `{"ok":true,"node":{"id":"n1","metadata":{"content":"` + strings.Repeat("a", 4000) + `"}}}`
	protected := `{"ok":false,"code":"waiting_approval","approvalId":"ap-1","taskId":"task-open"}`
	messages := []map[string]any{
		{"role": "user", "content": "旧问题"},
		{"role": "assistant", "toolCalls": []any{map[string]any{"id": "old-call", "name": "get_node", "arguments": map[string]any{"nodeId": "n1"}}}},
		{"role": "tool", "toolCallId": "old-call", "name": "get_node", "content": oldReceipt},
		{"role": "user", "content": "新问题"},
		{"role": "assistant", "toolCalls": []any{map[string]any{"id": "new-call", "name": "get_generation_task", "arguments": map[string]any{}}}},
		{"role": "tool", "toolCallId": "new-call", "name": "get_generation_task", "content": protected},
	}
	// 窗口足以容纳缩短后的旧回执与最新轮次，但容不下未缩短的 ~1000 tokens 旧回执。
	trimmed, ok := TrimContextWindow(messages, 200, 1400, 300, HeuristicTokenCounter{})
	if !ok {
		t.Fatal("缩短旧只读回执后应能放入窗口")
	}
	raw, _ := json.Marshal(trimmed)
	text := string(raw)
	if strings.Contains(text, strings.Repeat("a", 500)) {
		t.Fatalf("旧只读回执未缩短: %.300s", text)
	}
	if !strings.Contains(text, "旧问题") || !strings.Contains(text, "new-call") || !strings.Contains(text, "waiting_approval") {
		t.Fatalf("完整轮次或被保护引用丢失: %.500s", text)
	}
}

func TestTrimContextWindowStopsWhenLatestTurnOversized(t *testing.T) {
	// 5000 个 ASCII 字符约 1250 tokens。
	latest := "latest-" + strings.Repeat("x", 5000)
	messages := []map[string]any{
		{"role": "user", "content": "old"},
		{"role": "assistant", "content": "old-reply"},
		{"role": "user", "content": latest},
		{"role": "assistant", "toolCalls": []any{map[string]any{"id": "call-latest", "name": "get_generation_task", "arguments": map[string]any{}}}},
		{"role": "tool", "toolCallId": "call-latest", "name": "get_generation_task", "content": `{"taskId":"task-open","status":"running"}`},
	}
	if _, ok := TrimContextWindow(messages, 200, 1200, 300, HeuristicTokenCounter{}); ok {
		t.Fatal("最新轮次超限必须停止")
	}
	normal, ok := TrimContextWindow(messages, 100, 3000, 500, HeuristicTokenCounter{})
	if !ok || len(normal) == 0 {
		t.Fatal("足够窗口应保留")
	}
	raw, _ := json.Marshal(normal)
	if !strings.Contains(string(raw), "latest-") || !strings.Contains(string(raw), "task-open") {
		t.Fatalf("最新轮次或未结任务引用丢失: %.400s", raw)
	}
}

func TestTrimContextWindowUsesTokenBudgetNotUTF8Bytes(t *testing.T) {
	// 35,000 个汉字约 105KB UTF-8 字节（旧字节算法在 128k 窗口下会直接误杀），
	// 但按 Token 仅约 26,250 tokens，加上 ~25KB 工具 Schema（约 6,250 tokens）远小于 128k - 16k 预算。
	tools := make([]map[string]any, 0, 32)
	for i := 0; i < 32; i++ {
		tools = append(tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        "tool_item",
				"description": strings.Repeat("tool description schema text ", 20),
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{"prompt": map[string]any{"type": "string"}}},
			},
		})
	}
	fixedTokens := EstimateFixedContextTokens(HeuristicTokenCounter{}, strings.Repeat("系统指令", 500), tools, "auto", nil)
	messages := []map[string]any{
		{"role": "user", "content": strings.Repeat("感应灯分镜策划文案", 2000)},
		{"role": "assistant", "content": strings.Repeat("已完成分镜构思与节点规划", 1500)},
		{"role": "user", "content": "继续生成下一镜"},
	}
	trimmed, kept, ok := TrimContextWindowMapped(messages, fixedTokens, 128000, 16384, HeuristicTokenCounter{})
	if !ok {
		t.Fatalf("128k 窗口下约 35k tokens 不应误报 context_budget_exceeded (fixedTokens=%d)", fixedTokens)
	}
	if len(trimmed) != len(messages) || len(kept) != len(messages) {
		t.Fatalf("预算充足时不应裁剪消息: got=%d want=%d", len(trimmed), len(messages))
	}
}

func TestTrimContextWindowEstimatesMultimodalImagesWithoutBase64Inflation(t *testing.T) {
	// 构造 60KB 的伪 base64 data URL，验证不会按 60,000 字节暴算导致 4096 窗口误杀。
	fakeBase64 := "data:image/png;base64," + strings.Repeat("A", 60000)
	messages := []map[string]any{
		{
			"role": "user",
			"content": []any{
				map[string]any{"type": "text", "text": "请分析这张参考图的构图与光影"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": fakeBase64}},
			},
		},
	}
	trimmed, ok := TrimContextWindow(messages, 300, 4096, 1024, HeuristicTokenCounter{})
	if !ok || len(trimmed) != 1 {
		t.Fatal("多模态图片应按视觉 Token 估算，不应按 Base64 字节数误杀")
	}
}

func TestProjectCheckpointDeterministicInputs(t *testing.T) {
	inputs := []map[string]any{
		{"id": "n1", "type": "image", "metadata": map[string]any{"status": "success", "taskId": "task-1"}},
		{"id": "n2", "type": "text", "metadata": map[string]any{"content": "hello"}},
	}
	viewA := BuildProjectCheckpoint(ProjectCheckpointInput{CanvasRevision: 3, Nodes: inputs})
	viewB := BuildProjectCheckpoint(ProjectCheckpointInput{CanvasRevision: 3, Nodes: []map[string]any{inputs[1], inputs[0]}})
	if viewA.Hash == "" || viewA.Hash != viewB.Hash {
		t.Fatalf("检查点应对节点顺序稳定: %s vs %s", viewA.Hash, viewB.Hash)
	}
	if len(viewA.Objects) != 2 || viewA.Objects[0].ID != "n1" || viewA.Objects[0].TaskID != "task-1" {
		t.Fatalf("对象版本错误: %+v", viewA.Objects)
	}
	text := CheckpointContextText(viewA, 80)
	if len(text) > 82 {
		t.Fatalf("检查点上下文未限制长度: %d", len(text))
	}
}
