package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRepairToolHistoryRealReceiptPriorityDedupeAndOrphanHandling(t *testing.T) {
	messages := []map[string]any{
		{"role": "user", "content": "请继续"},
		{"role": "assistant", "toolCalls": []map[string]any{
			{"id": "c1", "name": "get_node", "arguments": map[string]any{"nodeId": "n1"}},
			{"id": "c2", "name": "update_node", "arguments": map[string]any{"nodeId": "n1"}},
			{"id": "c3", "name": "delete_node", "arguments": map[string]any{"nodeId": "n2"}},
		}},
		{"role": "tool", "toolCallId": "c1", "name": "get_node", "content": `{"ok":false,"code":"waiting_approval","message":"待确认"}`},
		{"role": "tool", "toolCallId": "c1", "name": "get_node", "content": `{"ok":true,"code":"","outcome":"completed","message":"真实回执"}`},
		{"role": "tool", "toolCallId": "c2", "name": "update_node", "content": `{"ok":false,"code":"waiting_approval","message":"待确认"}`},
		{"role": "tool", "toolCallId": "orphan", "name": "get_node", "content": `{"ok":true}`},
	}
	receipts := map[string]ToolReceipt{
		"c1": {CallID: "c1", Name: "get_node", Status: "completed", Outcome: "completed", ResultJSON: `{"ok":true,"code":"","outcome":"completed","message":"真实回执"}`},
		"c2": {CallID: "c2", Name: "update_node", Status: "pending", ResultJSON: `{"ok":false,"code":"waiting_approval","pending":true,"pendingCode":"waiting_approval"}`},
	}
	repaired := RepairToolHistory(messages, receipts)
	// 原消息不被修改。
	if strings.Contains(stringValue(messages[2]["content"]), "真实回执") {
		t.Fatal("修复不得修改原始审计消息")
	}
	toolContents := map[string]string{}
	for _, message := range repaired {
		if stringValue(message["role"]) == "tool" {
			toolContents[stringValue(message["toolCallId"])] = stringValue(message["content"])
		}
	}
	if len(toolContents) != 3 {
		t.Fatalf("重复结果应去重并补齐同批未执行调用: %+v", toolContents)
	}
	if !strings.Contains(toolContents["c1"], "真实回执") {
		t.Fatalf("真实终态回执必须优先于旧占位: %s", toolContents["c1"])
	}
	foundDeferred := false
	foundOrphan := false
	for _, message := range repaired {
		if stringValue(message["role"]) == "tool" && stringValue(message["toolCallId"]) == "c3" {
			var payload map[string]any
			if err := json.Unmarshal([]byte(stringValue(message["content"])), &payload); err != nil {
				t.Fatalf("c3 内容不是合法 JSON: %v", err)
			}
			if payload["code"] != "approval_deferred" || payload["requiredAction"] != "resend" || payload["deferred"] != true {
				t.Fatalf("同批未执行调用应补非错误 approval_deferred: %+v", payload)
			}
			foundDeferred = true
		}
		if stringValue(message["role"]) == "user" && strings.Contains(stringValue(message["content"]), "孤立工具结果") {
			foundOrphan = true
		}
	}
	if !foundDeferred || !foundOrphan {
		t.Fatalf("缺失 approval_deferred=%v 或孤立结果降级=%v: %+v", foundDeferred, foundOrphan, repaired)
	}
	if !strings.Contains(toolContents["c2"], "waiting_approval") {
		t.Fatalf("等待调用自身占位不应被改写为 approval_deferred: %s", toolContents["c2"])
	}
}

func TestRepairToolHistoryCompletedActionsInDeferredBatch(t *testing.T) {
	messages := []map[string]any{
		{"role": "assistant", "toolCalls": []map[string]any{
			{"id": "done-1", "name": "get_node", "arguments": map[string]any{"nodeId": "n1"}},
			{"id": "wait-1", "name": "update_node", "arguments": map[string]any{"nodeId": "n1", "title": "新标题"}},
			{"id": "skip-1", "name": "delete_node", "arguments": map[string]any{"nodeId": "n2"}},
		}},
		{"role": "tool", "toolCallId": "done-1", "name": "get_node", "content": `{"ok":true,"outcome":"completed","message":"已读取节点"}`},
		{"role": "tool", "toolCallId": "wait-1", "name": "update_node", "content": `{"ok":false,"code":"waiting_approval","pending":true}`},
	}
	receipts := map[string]ToolReceipt{
		"done-1": {CallID: "done-1", Name: "get_node", Status: "completed", Outcome: "completed", ResultJSON: `{"ok":true,"outcome":"completed","message":"已读取节点"}`},
		"wait-1": {CallID: "wait-1", Name: "update_node", Status: "pending", ResultJSON: `{"ok":false,"code":"waiting_approval"}`},
	}
	repaired := RepairToolHistory(messages, receipts)
	var deferred map[string]any
	for _, message := range repaired {
		if stringValue(message["role"]) == "tool" && stringValue(message["toolCallId"]) == "skip-1" {
			if err := json.Unmarshal([]byte(stringValue(message["content"])), &deferred); err != nil {
				t.Fatal(err)
			}
		}
	}
	if deferred == nil || deferred["code"] != "approval_deferred" {
		t.Fatalf("缺少同批未执行回执: %+v", repaired)
	}
	actions, _ := deferred["completedActions"].([]any)
	if len(actions) != 1 {
		t.Fatalf("completedActions 应只包含已完成前置动作: %+v", deferred)
	}
	first, _ := actions[0].(map[string]any)
	if first["callId"] != "done-1" || first["name"] != "get_node" || first["outcome"] != "completed" {
		t.Fatalf("completedActions 字段错误: %+v", first)
	}
}

func TestNormalizeEventKindRejectsLegacyAndUnknown(t *testing.T) {
	for _, legacy := range []string{"waiting_approval", "tool_result", "approval_decided", "", "unknown", "run_status;drop"} {
		if got := NormalizeEventKind(legacy); got != "unknown" {
			t.Fatalf("旧/未知事件 kind %q 应收敛为 unknown，实际 %q", legacy, got)
		}
	}
	for _, valid := range []string{"run_status", "tool_pending", "tool_completed", "tool_failed", "tool_deferred", "waiting_call", "memory_updated"} {
		if got := NormalizeEventKind(valid); got != valid {
			t.Fatalf("合法事件 kind %q 被改写为 %q", valid, got)
		}
	}
}
