package prompting

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func TestBuildCanvasContextJSONTasksCapAndPriority(t *testing.T) {
	nodes := make([]map[string]any, 0, 150)
	// 先放 130 个已完成任务节点
	for i := 0; i < 130; i++ {
		nodes = append(nodes, map[string]any{
			"id": fmt.Sprintf("done-%03d", i), "type": "image", "title": "已完成",
			"metadata": map[string]any{"status": "success", "taskId": fmt.Sprintf("t-done-%03d", i)},
		})
	}
	// 再放 10 个 loading 和 10 个 error 任务节点在列表尾部
	for i := 0; i < 10; i++ {
		nodes = append(nodes, map[string]any{
			"id": fmt.Sprintf("load-%02d", i), "type": "video", "title": "进行中",
			"metadata": map[string]any{"status": "loading", "taskId": fmt.Sprintf("t-load-%02d", i)},
		})
		nodes = append(nodes, map[string]any{
			"id": fmt.Sprintf("err-%02d", i), "type": "image", "title": "失败",
			"metadata": map[string]any{"status": "error", "taskId": fmt.Sprintf("t-err-%02d", i), "errorDetails": "boom"},
		})
	}
	raw := BuildCanvasContextJSON(CanvasContextInput{
		Project: agentdto.CanvasProjectSnapshot{
			ID: "p1", Title: "大画布", Nodes: nodes,
		},
	})
	var decoded struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("unmarshal canvas context failed: %v", err)
	}
	if len(decoded.Tasks) != MaxCanvasContextTasks {
		t.Fatalf("expected tasks capped at %d, got %d", MaxCanvasContextTasks, len(decoded.Tasks))
	}
	loadingCount, errorCount := 0, 0
	for _, task := range decoded.Tasks {
		switch task["status"] {
		case "loading":
			loadingCount++
		case "error":
			errorCount++
		}
	}
	if loadingCount != 10 || errorCount != 10 {
		t.Fatalf("expected all 10 loading and 10 error tasks prioritized, got loading=%d error=%d", loadingCount, errorCount)
	}
}

func TestConvertPiMessagesSourcedIgnoresDeveloperRole(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"role":"system","content":"system prompt"}`),
		json.RawMessage(`{"role":"developer","content":"injected developer override"}`),
		json.RawMessage(`{"role":"unknown_role","content":"should drop"}`),
		json.RawMessage(`{"role":"user","content":"你好"}`),
		json.RawMessage(`{"role":"assistant","content":"收到"}`),
	}
	messages, sources := ConvertPiMessagesSourced(raw, nil)
	if len(messages) != 2 || len(sources) != 2 {
		t.Fatalf("expected only user+assistant messages, got len=%d messages=%+v", len(messages), messages)
	}
	if messages[0]["role"] != "user" || messages[1]["role"] != "assistant" {
		t.Fatalf("unexpected roles: %+v", messages)
	}
}

func TestInsertRunContextMessagesSourced(t *testing.T) {
	messages := []map[string]any{
		{"role": "assistant", "content": "上一轮回复"},
		{"role": "user", "content": "本轮问题"},
	}
	sources := []MessageSource{DefaultConversationSource(), DefaultConversationSource()}
	outMsgs, outSources := InsertRunContextMessagesSourced(messages, sources, []agentservice.RunContextMessage{
		{Source: "agent_profile", Content: "用户偏好：电影感"},
	})
	if len(outMsgs) != 3 || len(outSources) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(outMsgs))
	}
	if outMsgs[1]["content"] != "用户偏好：电影感" || outSources[1].Category != agentservice.ContextCategoryMemory {
		t.Fatalf("expected memory message inserted before last user message, got msg=%+v src=%+v", outMsgs[1], outSources[1])
	}
}

func TestBuilderWithPromptAssetDirAndSuggestions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "core.md"), []byte("CUSTOM CORE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workflow.md"), []byte("WORKFLOW SKILL"), 0o600); err != nil {
		t.Fatal(err)
	}
	builder := &Builder{PromptAssetDir: dir}
	sections := builder.SystemPromptSections(SystemPromptInput{
		Project:        agentdto.CanvasProjectSnapshot{ID: "p1", Title: "测试项目", Revision: 5},
		PermissionMode: "auto",
		HasPermission:  true,
		MaxCredits:     50,
		Prompt:         "帮我规划分镜",
	})
	joined := JoinPromptSections(sections)
	if !strings.Contains(joined, "CUSTOM CORE") || !strings.Contains(joined, "WORKFLOW SKILL") {
		t.Fatalf("expected core and workflow skills loaded from PromptAssetDir, got: %s", joined)
	}
	if got := ExtractReplySuggestions(`["继续生成"]`, "继续", agentdto.WorkSnapshot{}, "auto", nil, map[string]bool{"generate_image": true}, "wait-1"); got != nil {
		t.Fatalf("expected nil suggestions when waitingCallID is non-empty, got %+v", got)
	}
}
