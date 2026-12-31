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
	if got, _ := ExtractFinalReplyTail(`{"suggestions":[{"text":"请继续分析分镜"}]}`, "继续", agentdto.WorkSnapshot{}, "auto", nil, map[string]bool{"generate_image": true}, "wait-1", true); got != nil {
		t.Fatalf("expected nil suggestions when waitingCallID is non-empty, got %+v", got)
	}
}

func TestBuildCanvasContextJSONProjectsProductAndCharacterCardsWithoutFakeMediaURL(t *testing.T) {
	nodes := []map[string]any{
		{
			"id":    "prod-1",
			"type":  "product",
			"title": "植萃洗衣液商品卡",
			"metadata": map[string]any{
				"status":       "success",
				"content":      "植萃香氛洗衣液 · 深蓝磨砂提手大桶装",
				"sourceCardId": "card-prod-1",
				"productCard": map[string]any{
					"name":           "植萃香氛洗衣液",
					"visualAnchor":   "深蓝磨砂提手大桶装，金色泵头与白色植物插画标贴",
					"verifiedSpecs":  "5kg/桶",
					"sellingPoints":  []any{"72小时留香", "深层酵素去渍", "低泡易漂洗"},
					"avoidClaims":    "禁写100%除菌与医疗级杀菌",
					"activeImageIds": []any{"img-1", "img-2"},
					"images": []any{
						map[string]any{"id": "img-1", "angle": "front", "storageKey": "resource:r-front"},
						map[string]any{"id": "img-2", "angle": "back", "storageKey": "resource:r-back"},
						map[string]any{"id": "img-3", "angle": "detail", "storageKey": "resource:r-detail"},
					},
				},
			},
		},
		{
			"id":    "char-1",
			"type":  "character",
			"title": "林晓角色卡",
			"metadata": map[string]any{
				"status":  "success",
				"content": "林晓 · 女主角 · 造型：都市风衣",
				"characterCard": map[string]any{
					"name":                   "林晓",
					"role":                   "女主角",
					"aliases":                []any{"晓晓"},
					"gender":                 "女",
					"age":                    "26岁",
					"personality":            "冷静果断",
					"appearance":             "齐肩黑发，琥珀色瞳孔",
					"bodyStyle":              "高挑修长",
					"clothing":               "米色双排扣风衣",
					"props":                  "银色怀表",
					"consistencyLock":        "右眼下方泪痣，琥珀色瞳孔",
					"voiceName":              "温柔御姐音",
					"voiceLanguage":          "普通话",
					"voiceTimbre":            "清冷低沉",
					"voiceSampleResourceKey": "resource:voice-1",
					"selectedOutfitId":       "outfit-1",
					"outfits": []any{
						map[string]any{"id": "outfit-1", "label": "都市风衣", "storageKey": "resource:char-1"},
					},
				},
			},
		},
	}

	raw := BuildCanvasContextJSON(CanvasContextInput{
		Project: agentdto.CanvasProjectSnapshot{
			ID: "p-anchor", Title: "电商与短剧画布", Nodes: nodes,
		},
	})
	if !strings.Contains(raw, "5kg/桶") || !strings.Contains(raw, "72小时留香") {
		t.Fatalf("expected BuildCanvasContextJSON to contain product verifiedSpecs and sellingPoints, got: %s", raw)
	}

	var decoded struct {
		Nodes           []map[string]any `json:"nodes"`
		AnchorCardIndex []map[string]any `json:"anchorCardIndex"`
	}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("unmarshal canvas context failed: %v", err)
	}
	if len(decoded.AnchorCardIndex) != 2 {
		t.Fatalf("expected 2 entries in anchorCardIndex, got %+v", decoded.AnchorCardIndex)
	}

	byID := map[string]map[string]any{}
	for _, n := range decoded.Nodes {
		id, _ := n["id"].(string)
		byID[id] = n
	}

	prodNode := byID["prod-1"]
	if _, hasFakeURL := prodNode["mediaUrl"]; hasFakeURL {
		t.Fatalf("product node must NOT leak metadata.content into mediaUrl: %+v", prodNode)
	}
	if prodNode["hasMedia"] != true || prodNode["activeImageCount"] != float64(2) {
		t.Fatalf("unexpected product media flags: %+v", prodNode)
	}
	prodCard, _ := prodNode["productCard"].(map[string]any)
	if prodCard["verifiedSpecs"] != "5kg/桶" || prodCard["avoidClaims"] != "禁写100%除菌与医疗级杀菌" {
		t.Fatalf("unexpected productCard projection: %+v", prodCard)
	}

	charNode := byID["char-1"]
	if _, hasFakeURL := charNode["mediaUrl"]; hasFakeURL {
		t.Fatalf("character node must NOT leak metadata.content into mediaUrl: %+v", charNode)
	}
	if charNode["hasMedia"] != true || charNode["activeImageCount"] != float64(1) {
		t.Fatalf("unexpected character media flags: %+v", charNode)
	}
	charCard, _ := charNode["characterCard"].(map[string]any)
	if charCard["name"] != "林晓" || charCard["selectedOutfit"] != "都市风衣" || charCard["hasVoiceSample"] != true ||
		charCard["voiceName"] != "温柔御姐音" || charCard["consistencyLock"] != "右眼下方泪痣，琥珀色瞳孔" {
		t.Fatalf("unexpected characterCard projection: %+v", charCard)
	}
}
