package service

import (
	"encoding/json"
	"testing"
)

func TestRepairToolHistoryCoversNonApprovalCrashAndPrefersTerminalReceipt(t *testing.T) {
	messages := []map[string]any{
		{"role": "user", "content": "帮我改标题并生成一张图"},
		{
			"role": "assistant",
			"toolCalls": []map[string]any{
				{"id": "call-done", "name": "patch_node", "arguments": map[string]any{"nodeId": "n1"}},
				{"id": "call-crashed", "name": "generate_image", "arguments": map[string]any{"prompt": "cat"}},
			},
		},
		// 模拟进程在工具批次返回前崩溃，随后用户继续发新消息追问。
		{"role": "user", "content": "刚才怎么断了？"},
	}

	receipts := map[string]ToolReceipt{
		"call-done": {
			CallID:     "call-done",
			Name:       "patch_node",
			Status:     "completed",
			Outcome:    "completed",
			ResultJSON: `{"ok":true,"nodeId":"n1","revision":5}`,
		},
	}

	repaired, sourceMap := RepairToolHistoryWithSourceMap(messages, receipts)
	if len(repaired) != 5 || len(sourceMap) != 5 {
		t.Fatalf("expected 5 messages (user, assistant, 2 repaired tool results, user), got %d", len(repaired))
	}
	if repaired[2]["role"] != "tool" || repaired[2]["toolCallId"] != "call-done" {
		t.Fatalf("expected index 2 to restore call-done receipt, got %+v", repaired[2])
	}
	if repaired[2]["content"] != `{"ok":true,"nodeId":"n1","revision":5}` {
		t.Fatalf("expected persisted terminal receipt content, got %v", repaired[2]["content"])
	}
	if repaired[3]["role"] != "tool" || repaired[3]["toolCallId"] != "call-crashed" {
		t.Fatalf("expected index 3 to synthesize interrupted placeholder, got %+v", repaired[3])
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stringValue(repaired[3]["content"])), &payload); err != nil {
		t.Fatalf("invalid synthesized tool content: %v", err)
	}
	if payload["code"] != "tool_call_interrupted" || payload["interrupted"] != true {
		t.Fatalf("expected tool_call_interrupted placeholder, got %+v", payload)
	}
	if sourceMap[2] != -1 || sourceMap[3] != -1 || sourceMap[4] != 2 {
		t.Fatalf("unexpected sourceMap: %v", sourceMap)
	}
}
