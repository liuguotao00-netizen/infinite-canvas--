package effectiveinput

import (
	"testing"
)

func TestBuildNodeInputSnapshotMatchesFrontendGolden(t *testing.T) {
	// 与前端主图01 真实画布数据逐字符对拍，验证 parameters、model、entries 与 fingerprint 与前端 json-canonicalize 完全一致。
	prompt := "以图片1的薰衣草洗衣粉桶为唯一产品参考，生成 1:1 电商白底首图。"
	srcNode := map[string]any{
		"id":    "image-src-1",
		"type":  "image",
		"title": "原图",
		"metadata": map[string]any{
			"storageKey": "resource:3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686",
			"content":    "/api/resources/3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686/file",
			"status":     "success",
		},
	}
	targetNode := map[string]any{
		"id":    "image-out-1",
		"type":  "image",
		"title": "主图01",
		"metadata": map[string]any{
			"size":            "1024x1024",
			"quality":         "auto",
			"count":           float64(1),
			"model":           "qwen-image-3.0",
			"channelId":       "6a3865e3-cede-432c-9fb9-b0e39b8fe1f2",
			"prompt":          prompt,
			"composerContent": prompt,
			"status":          "success",
			"generationSpec": map[string]any{
				"version":       float64(1),
				"mode":          "image",
				"prompt":        prompt,
				"textInputMode": "append-sources",
				"options": map[string]any{
					"size":    "1024x1024",
					"quality": "auto",
					"count":   float64(1),
				},
				"referenceBindings": []any{
					map[string]any{
						"id":         "image-src-1",
						"nodeId":     "image-src-1",
						"mediaType":  "image",
						"role":       "reference",
						"order":      float64(0),
						"resolution": "latest",
					},
				},
			},
		},
	}
	connections := []map[string]any{
		{"id": "conn-1", "fromNodeId": "image-src-1", "toNodeId": "image-out-1"},
	}

	snap := BuildNodeInputSnapshot([]map[string]any{srcNode, targetNode}, connections, targetNode)
	if snap == nil {
		t.Fatal("BuildNodeInputSnapshot returned nil")
	}
	wantModel := "qwen-image-3.0@6a3865e3-cede-432c-9fb9-b0e39b8fe1f2"
	if snap.Model != wantModel {
		t.Fatalf("model = %q, want %q", snap.Model, wantModel)
	}
	wantParams := `["1024x1024","auto","",1,"","","","","","","","","","","","","","",{"count":1,"quality":"auto","size":"1024x1024"}]`
	if snap.Parameters != wantParams {
		t.Fatalf("parameters = %s, want %s", snap.Parameters, wantParams)
	}
	if len(snap.Entries) != 1 {
		t.Fatalf("entries len = %d, want 1", len(snap.Entries))
	}
	entry := snap.Entries[0]
	if entry.Kind != "image" || entry.Role != "reference" || entry.Order != 0 || entry.NodeID != "image-src-1" || entry.ResourceID != "resource:3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686" || entry.Resolution != "latest" {
		t.Fatalf("unexpected entry: %+v", entry)
	}
	wantFP := `[[["reference",0,"image","resource:3b2fb239-ef4f-4de7-bb6e-ce9a55b2f686","latest",""]],"以图片1的薰衣草洗衣粉桶为唯一产品参考，生成 1:1 电商白底首图。","qwen-image-3.0@6a3865e3-cede-432c-9fb9-b0e39b8fe1f2","[\"1024x1024\",\"auto\",\"\",1,\"\",\"\",\"\",\"\",\"\",\"\",\"\",\"\",\"\",\"\",\"\",\"\",\"\",\"\",{\"count\":1,\"quality\":\"auto\",\"size\":\"1024x1024\"}]"]`
	if snap.Fingerprint != wantFP {
		t.Fatalf("fingerprint mismatch:\ngot:  %s\nwant: %s", snap.Fingerprint, wantFP)
	}
}

func TestBuildNodeInputSnapshotLogicalModelAndNestedJSONParams(t *testing.T) {
	targetNode := map[string]any{
		"id":   "vid-1",
		"type": "video",
		"metadata": map[string]any{
			"logicalModelId":  "lm-video-1",
			"prompt":          "镜头推近 <10s>",
			"seconds":         float64(10),
			"vquality":        "720p",
			"imageParameters": `{"b":2,"a":1}`,
			"generationSpec": map[string]any{
				"version": 1,
				"mode":    "video",
				"options": map[string]any{"durationSeconds": 10, "resolution": "720p"},
			},
		},
	}
	snap := BuildNodeInputSnapshot([]map[string]any{targetNode}, nil, targetNode)
	if snap == nil {
		t.Fatal("snapshot is nil")
	}
	if snap.Model != "logical:lm-video-1" {
		t.Fatalf("model = %q, want logical:lm-video-1", snap.Model)
	}
	// 验证不转义 HTML 符号且嵌套 JSON 字符串按键序规范化，空 entries 序列化为 []。
	wantParams := `["","","","","","","","","{\"a\":1,\"b\":2}",10,"720p","","","","","","","",{"durationSeconds":10,"resolution":"720p"}]`
	if snap.Parameters != wantParams {
		t.Fatalf("parameters = %s, want %s", snap.Parameters, wantParams)
	}
	mapped := snap.Map()
	if entries, ok := mapped["entries"].([]any); !ok || len(entries) != 0 {
		t.Fatalf("expected non-nil empty entries slice, got %#v", mapped["entries"])
	}
	if snap.Prompt != "镜头推近 <10s>" {
		t.Fatalf("prompt = %q", snap.Prompt)
	}
}
