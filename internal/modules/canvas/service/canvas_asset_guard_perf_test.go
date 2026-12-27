package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func benchmarkCanvasDocument(nodeCount int) json.RawMessage {
	type media struct {
		AssetID      string `json:"assetId"`
		StorageKey   string `json:"storageKey"`
		Content      string `json:"content"`
		Prompt       string `json:"prompt"`
		MediaVersion []any  `json:"mediaVersions"`
	}
	type node struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Title    string `json:"title"`
		Metadata media  `json:"metadata"`
	}
	nodes := make([]node, 0, nodeCount)
	for i := 0; i < nodeCount; i++ {
		nodes = append(nodes, node{
			ID: fmt.Sprintf("node-%d", i), Type: "image", Title: "节点",
			Metadata: media{
				AssetID:    fmt.Sprintf("asset-%d", i),
				StorageKey: fmt.Sprintf("resource:res-%d", i),
				Content:    fmt.Sprintf("/api/resources/res-%d/file", i),
				Prompt:     strings.Repeat("提示词", 80),
				MediaVersion: []any{map[string]any{
					"id": fmt.Sprintf("v-%d", i),
					"media": map[string]any{
						"assetId":    fmt.Sprintf("asset-old-%d", i),
						"storageKey": fmt.Sprintf("resource:res-old-%d", i),
					},
				}},
			},
		})
	}
	raw, _ := json.Marshal(map[string]any{
		"id":          "perf-canvas",
		"title":       "性能测试",
		"nodes":       nodes,
		"connections": []any{},
		"chatSessions": []any{map[string]any{
			"id": "session-1",
			"messages": []any{map[string]any{
				"id": "msg-1",
				"images": []any{map[string]any{
					"assetId":    "asset-preview",
					"storageKey": "resource:res-preview",
				}},
			}},
		}},
	})
	return raw
}

func BenchmarkCanvasMediaAssetReferences(b *testing.B) {
	raw := benchmarkCanvasDocument(100)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := CanvasMediaAssetReferences(raw); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCanvasAssetReferences(b *testing.B) {
	raw := benchmarkCanvasDocument(100)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CanvasAssetReferences(raw); err != nil {
			b.Fatal(err)
		}
	}
}

// TestCanvasMediaAssetReferencesRejectsMalformedWithoutPartialResult 保护单次解析后的错误语义与引用结果。
func TestCanvasMediaAssetReferencesRejectsMalformedWithoutPartialResult(t *testing.T) {
	if _, _, err := CanvasMediaAssetReferences(json.RawMessage(`{not-json`)); err == nil {
		t.Fatal("malformed canvas document must be rejected")
	}
	raw := benchmarkCanvasDocument(3)
	references, resourceIDs, err := CanvasMediaAssetReferences(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(references) != 3 {
		t.Fatalf("primary media references = %d, want 3", len(references))
	}
	seen := map[string]bool{}
	for _, id := range resourceIDs {
		seen[id] = true
	}
	if !seen["res-0"] || !seen["res-old-0"] || !seen["res-preview"] {
		t.Fatalf("resource ids must include active, history and preview references: %v", resourceIDs)
	}
}
