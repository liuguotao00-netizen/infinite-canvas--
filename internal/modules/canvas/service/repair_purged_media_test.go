package service

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
)

func TestRepairPurgedCanvasMediaOnSave(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const owner = "owner-repair-media"
	now := time.Now().UTC()
	// 只在 resources 表中保留 res-keep；res-purged 已被强删（不存在）。
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-keep", UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "repair/keep.png", MimeType: "image/png", Size: 8,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	persisted := json.RawMessage(`{
		"id": "canvas-repair",
		"title": "断链修复",
		"nodes": [
			{
				"id": "n-purged",
				"type": "image",
				"title": "被强删的图片",
				"metadata": {
					"storageKey": "resource:res-purged",
					"content": "/api/resources/res-purged/file",
					"previewContent": "/api/resources/res-purged/file",
					"assetId": "asset-purged",
					"status": "completed",
					"taskId": "task-old",
					"taskStatus": "succeeded",
					"mediaVersions": [
						{"id": "v-purged", "media": {"storageKey": "resource:res-purged"}},
						{"id": "v-keep", "media": {"storageKey": "resource:res-keep"}}
					],
					"imageRotation": {"original": {"storageKey": "resource:res-purged"}}
				}
			},
			{
				"id": "n-keep",
				"type": "image",
				"title": "正常图片",
				"metadata": {
					"storageKey": "resource:res-keep",
					"content": "/api/resources/res-keep/file",
					"assetId": "asset-keep"
				}
			}
		],
		"connections": []
	}`)

	// 保存时精确路径修复：历史同路径断链被剥离并重置任务绑定，保留健康节点与健康版本；
	// 本次新引入的无效资源 res-forged 必须原样保留（交由 validateMediaTx 拦截）。
	candidateWithForged := json.RawMessage(`{
		"id": "canvas-repair",
		"title": "更新标题",
		"nodes": [
			{
				"id": "n-purged",
				"type": "image",
				"title": "被强删的图片",
				"metadata": {
					"storageKey": "resource:res-purged",
					"content": "/api/resources/res-purged/file",
					"previewContent": "/api/resources/res-purged/file",
					"assetId": "asset-purged",
					"status": "completed",
					"taskId": "task-old",
					"taskStatus": "succeeded",
					"mediaVersions": [
						{"id": "v-purged", "media": {"storageKey": "resource:res-purged"}},
						{"id": "v-keep", "media": {"storageKey": "resource:res-keep"}}
					],
					"imageRotation": {"original": {"storageKey": "resource:res-purged"}}
				}
			},
			{
				"id": "n-keep",
				"type": "image",
				"title": "正常图片",
				"metadata": {
					"storageKey": "resource:res-keep",
					"content": "/api/resources/res-keep/file",
					"assetId": "asset-keep"
				}
			},
			{
				"id": "n-forged",
				"type": "image",
				"title": "新引入无效资源",
				"metadata": {
					"storageKey": "resource:res-forged",
					"content": "/api/resources/res-forged/file",
					"assetId": "asset-forged"
				}
			}
		],
		"connections": []
	}`)
	repairedOnSave, err := RepairPurgedCanvasMediaOnSave(store, owner, persisted, candidateWithForged)
	if err != nil {
		t.Fatalf("repair on save: %v", err)
	}
	if strings.Contains(string(repairedOnSave), "res-purged") {
		t.Fatalf("persisted stale reference must be stripped on save: %s", repairedOnSave)
	}
	if !strings.Contains(string(repairedOnSave), "res-forged") {
		t.Fatalf("newly introduced invalid reference must NOT be stripped: %s", repairedOnSave)
	}
	var doc map[string]any
	if err := json.Unmarshal(repairedOnSave, &doc); err != nil {
		t.Fatalf("unmarshal repaired: %v", err)
	}
	nodes := doc["nodes"].([]any)
	purgedMeta := nodes[0].(map[string]any)["metadata"].(map[string]any)
	for _, field := range []string{"storageKey", "content", "previewContent", "assetId", "taskId", "taskStatus", "imageRotation"} {
		if _, exists := purgedMeta[field]; exists {
			t.Fatalf("field %q should be cleared on purged node, meta=%#v", field, purgedMeta)
		}
	}
	if purgedMeta["status"] != "idle" {
		t.Fatalf("purged node status = %v, want idle", purgedMeta["status"])
	}
	versions, _ := purgedMeta["mediaVersions"].([]any)
	if len(versions) != 1 || versions[0].(map[string]any)["id"] != "v-keep" {
		t.Fatalf("mediaVersions should keep only healthy versions, got %#v", versions)
	}
	keepMeta := nodes[1].(map[string]any)["metadata"].(map[string]any)
	if keepMeta["storageKey"] != "resource:res-keep" || keepMeta["assetId"] != "asset-keep" {
		t.Fatalf("healthy node must stay intact, got %#v", keepMeta)
	}
}
