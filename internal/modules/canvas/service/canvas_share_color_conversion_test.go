package service

import (
	"strings"
	"testing"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
)

// TestPublicCanvasSharePreservesColorGradeAndRewritesMediaConversion 验证：
// 1. 公开分享保留 colorGrade 调色参数与 mediaConversion 预处理状态；
// 2. media-conversion 节点的产出图（content 与子对象 URL）均被重写为免登公开分享代理 URL 并注册进 allowedResources；
// 3. 源账号 storageKey/resourceKey 严格剥离。
func TestPublicCanvasSharePreservesColorGradeAndRewritesMediaConversion(t *testing.T) {
	const token = "share-token-0123456789abcdef0123456789abcdef"
	project := canvasmodel.CanvasProject{
		ID: "canvas-share-cg-mc",
		ProjectData: `{
			"id": "canvas-share-cg-mc",
			"title": "调色与图像预处理分享测试",
			"nodes": [
				{
					"id": "n-cg",
					"type": "colorgrade",
					"title": "电影感调色",
					"metadata": {
						"status": "idle",
						"colorGrade": {
							"brightness": 112,
							"contrast": 118,
							"saturate": 105,
							"hueRotate": -6,
							"sepia": 10,
							"presetId": "teal-orange"
						}
					}
				},
				{
					"id": "n-mc",
					"type": "media-conversion",
					"title": "Canny 线稿",
					"metadata": {
						"status": "success",
						"storageKey": "resource:res-mc-out-1",
						"content": "/api/resources/res-mc-out-1/file",
						"mediaConversion": {
							"operation": "edge-canny",
							"status": "completed",
							"edgeSensitivity": 65,
							"maxDimension": 2048,
							"resultUrl": "/api/resources/res-mc-out-1/file",
							"storageKey": "resource:res-mc-out-1"
						}
					}
				}
			],
			"connections": []
		}`,
	}

	view, allowed, err := PublicCanvasProject(project, token)
	if err != nil {
		t.Fatalf("PublicCanvasProject failed: %v", err)
	}
	if len(view.Nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(view.Nodes))
	}

	// 1. 验证 colorGrade 节点保留调色参数。
	cgMeta := view.Nodes[0].Metadata
	cgObj, ok := cgMeta["colorGrade"].(map[string]any)
	if !ok || cgObj == nil {
		t.Fatalf("expected colorGrade preserved in public share, got %#v", cgMeta)
	}
	if cgObj["presetId"] != "teal-orange" || cgObj["brightness"] != float64(112) {
		t.Fatalf("unexpected colorGrade payload: %#v", cgObj)
	}

	// 2. 验证 media-conversion 节点保留 mediaConversion 且产出图重写为免登公开分享代理 URL。
	mcMeta := view.Nodes[1].Metadata
	wantURL := "/api/public/canvas-shares/" + token + "/resources/res-mc-out-1/file"
	if mcMeta["content"] != wantURL {
		t.Fatalf("media-conversion content = %v, want %q", mcMeta["content"], wantURL)
	}
	if _, leaked := mcMeta["storageKey"]; leaked {
		t.Fatalf("media-conversion storageKey must be stripped: %#v", mcMeta)
	}
	mcObj, ok := mcMeta["mediaConversion"].(map[string]any)
	if !ok || mcObj == nil {
		t.Fatalf("expected mediaConversion preserved in public share, got %#v", mcMeta)
	}
	if mcObj["operation"] != "edge-canny" || mcObj["status"] != "completed" {
		t.Fatalf("unexpected mediaConversion state: %#v", mcObj)
	}
	if mcObj["resultUrl"] != wantURL {
		t.Fatalf("mediaConversion.resultUrl = %v, want %q", mcObj["resultUrl"], wantURL)
	}
	if _, leaked := mcObj["storageKey"]; leaked {
		t.Fatalf("mediaConversion.storageKey must be stripped: %#v", mcObj)
	}
	if !allowed["res-mc-out-1"] {
		t.Fatalf("expected res-mc-out-1 in allowedResources, got %#v", allowed)
	}
	if !isCanvasMediaKind("media-conversion") {
		t.Fatal("expected isCanvasMediaKind(\"media-conversion\") == true")
	}
	if !strings.HasPrefix(wantURL, "/api/public/canvas-shares/") {
		t.Fatal("invalid share URL prefix")
	}
}
