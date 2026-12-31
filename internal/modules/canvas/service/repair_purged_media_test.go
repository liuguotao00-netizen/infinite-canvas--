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

func TestCanvasAssetGuardDetectsTextNodeEmbeddedResourcesAndRepairStripsOnlyPurgedURLs(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const owner = "owner-text-embedded"
	now := time.Now().UTC()
	for _, id := range []string{"res-text-keep-1", "res-text-keep-2"} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: id, UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "repair/" + id + ".png", MimeType: "image/png", Size: 8,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	persisted := json.RawMessage(`{
		"id": "canvas-text-embedded",
		"title": "文本内嵌多图",
		"nodes": [
			{
				"id": "n-text",
				"type": "text",
				"title": "分镜说明",
				"metadata": {
					"content": "首图 ![A](/api/resources/res-text-keep-1/file)，已删 ![B](/api/resources/res-text-purged/file?v=1)，尾图 [C](resource:res-text-keep-2)！"
				}
			}
		],
		"connections": []
	}`)

	// 1. 反向素材守卫必须覆盖非媒体节点（text）的 metadata.content 全部内嵌资源（归类为 primary）。
	refs, err := CanvasAssetReferences(persisted)
	if err != nil {
		t.Fatalf("CanvasAssetReferences failed: %v", err)
	}
	primaryRes := map[string]bool{}
	for _, ref := range refs {
		if ref.NodeID == "n-text" && ref.Scope == CanvasAssetReferenceScopePrimary && ref.ResourceID != "" {
			primaryRes[ref.ResourceID] = true
		}
	}
	for _, wantID := range []string{"res-text-keep-1", "res-text-purged", "res-text-keep-2"} {
		if !primaryRes[wantID] {
			t.Fatalf("text node embedded resource %q missing from primary refs: %+v", wantID, refs)
		}
	}

	// 2. 断链修复在多 URL 文本中仅精准剥离已强删的 res-text-purged，完整保留同一段文本中的其余健康 URL，
	// 且对本次保存新引入的无效 res-text-forged 原样保留交由 validateMediaTx 拦截。
	candidate := json.RawMessage(`{
		"id": "canvas-text-embedded",
		"title": "文本内嵌多图",
		"nodes": [
			{
				"id": "n-text",
				"type": "text",
				"title": "分镜说明",
				"metadata": {
					"content": "首图 ![A](/api/resources/res-text-keep-1/file)，已删 ![B](/api/resources/res-text-purged/file?v=1)，新造 ![D](/api/resources/res-text-forged/file)，尾图 [C](resource:res-text-keep-2)！"
				}
			}
		],
		"connections": []
	}`)
	repaired, err := RepairPurgedCanvasMediaOnSave(store, owner, persisted, candidate)
	if err != nil {
		t.Fatalf("RepairPurgedCanvasMediaOnSave failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(repaired, &doc); err != nil {
		t.Fatal(err)
	}
	gotContent := doc["nodes"].([]any)[0].(map[string]any)["metadata"].(map[string]any)["content"].(string)
	wantContent := "首图 ![A](/api/resources/res-text-keep-1/file)，已删 ![B]()，新造 ![D](/api/resources/res-text-forged/file)，尾图 [C](resource:res-text-keep-2)！"
	if gotContent != wantContent {
		t.Fatalf("multi-URL text repair mismatch:\n got: %q\nwant: %q", gotContent, wantContent)
	}
}

// TestResetPurgedCanvasNodeTaskBindingsClearsAllRuntimeTransientKeys 验证主媒体被强删保存修复时，
// 通过 document.IsRuntimeTransientNodeMetadataKey 单源清单清除全部运行态/瞬态键（含此前遗漏的 10 个键），
// 同时保留非瞬态用户创作配置字段。
func TestResetPurgedCanvasNodeTaskBindingsClearsAllRuntimeTransientKeys(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const owner = "owner-repair-all-transient"

	allTransientKeys := []string{
		"fileUploadProgress", "progress", "startedAt", "fileUpload",
		"taskId", "taskBackend", "taskStatus", "taskError", "taskErrorCode", "taskProgress",
		"taskStage", "taskMediaStage", "taskCanRecoverMedia", "taskProvider",
		"taskStartedAt", "taskCompletedAt", "taskDurationMs", "taskOfficialStatus",
		"taskReceiptRecorded", "taskCreatedAt", "taskUpdatedAt", "taskClientOperationId",
		"clientTaskId", "deliveryReceipt", "retryOf", "attemptGroupId",
		"error", "errorDetails", "generationErrorCode", "generationOutputCount",
		"generationFailure", "generationEffectKeys",
		"failedPromptFingerprint", "resourceReloadAvailable", "agentGenerationContinuation",
		"videoDraft", "videoDraftStage", "videoDraftSourceTaskId",
		"videoDraftResolution", "videoDraftError", "videoDraftReferenceOnly",
	}

	meta := map[string]any{
		"storageKey":     "resource:res-purged-all",
		"content":        "/api/resources/res-purged-all/file",
		"previewContent": "/api/resources/res-purged-all/file",
		"assetId":        "asset-purged-all",
		"status":         "loading",
		"prompt":         "保留的用户提示词",
		"size":           "1024x1024",
	}
	for _, key := range allTransientKeys {
		meta[key] = "transient-value-" + key
	}
	meta["videoDraft"] = true
	meta["videoDraftStage"] = "final_generating"
	meta["videoDraftReferenceOnly"] = true

	docRaw, err := json.Marshal(map[string]any{
		"id":    "canvas-all-transient",
		"title": "瞬态键全清测试",
		"nodes": []any{
			map[string]any{
				"id":       "n-purged-all",
				"type":     "video",
				"title":    "带完整运行态与样片键的被删视频",
				"metadata": meta,
			},
		},
		"connections": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}

	repaired, err := RepairPurgedCanvasMediaOnSave(store, owner, docRaw, docRaw)
	if err != nil {
		t.Fatalf("RepairPurgedCanvasMediaOnSave failed: %v", err)
	}
	var gotDoc map[string]any
	if err := json.Unmarshal(repaired, &gotDoc); err != nil {
		t.Fatalf("unmarshal repaired: %v", err)
	}
	gotMeta := gotDoc["nodes"].([]any)[0].(map[string]any)["metadata"].(map[string]any)
	for _, key := range append([]string{"storageKey", "content", "previewContent", "assetId"}, allTransientKeys...) {
		if _, exists := gotMeta[key]; exists {
			t.Fatalf("purged node must clear transient/binding key %q, remaining=%#v", key, gotMeta)
		}
	}
	if gotMeta["status"] != "idle" {
		t.Fatalf("purged node status = %v, want idle", gotMeta["status"])
	}
	if gotMeta["prompt"] != "保留的用户提示词" || gotMeta["size"] != "1024x1024" {
		t.Fatalf("non-transient user config must be preserved, got %#v", gotMeta)
	}
}

// TestRepairPurgedCanvasMediaCompactsProductCardEmptySlotsAndFixesActiveImageIds 验证：
// 1. 商品卡部分图片被强删断链自愈后，空槽位被紧凑过滤，activeImageIds 剔除失效槽位并指向有效图；
// 2. 商品卡全部图片被强删后，回退保留 1 个干净占位槽且 activeImageIds 为空。
func TestRepairPurgedCanvasMediaCompactsProductCardEmptySlotsAndFixesActiveImageIds(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const owner = "owner-repair-product-card"
	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-prod-keep", UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "repair/prod-keep.png", MimeType: "image/png", Size: 16,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// 场景 A：2 张图里 img-1 已被强删，img-2 健康；原 activeImageIds 仅选中 img-1。
	docPartial := json.RawMessage(`{
		"id": "canvas-prod-partial",
		"title": "商品卡部分断链",
		"nodes": [
			{
				"id": "n-prod-1",
				"type": "product",
				"title": "测试商品",
				"metadata": {
					"productCard": {
						"name": "测试商品",
						"sellingPoints": ["轻便"],
						"activeImageIds": ["img-1"],
						"images": [
							{"id": "img-1", "angle": "front", "storageKey": "resource:res-prod-purged", "previewUrl": "/api/resources/res-prod-purged/file"},
							{"id": "img-2", "angle": "side", "storageKey": "resource:res-prod-keep", "previewUrl": "/api/resources/res-prod-keep/file"}
						]
					}
				}
			}
		],
		"connections": []
	}`)
	repairedA, err := RepairPurgedCanvasMediaOnSave(store, owner, docPartial, docPartial)
	if err != nil {
		t.Fatalf("RepairPurgedCanvasMediaOnSave partial failed: %v", err)
	}
	var parsedA map[string]any
	if err := json.Unmarshal(repairedA, &parsedA); err != nil {
		t.Fatal(err)
	}
	cardA := parsedA["nodes"].([]any)[0].(map[string]any)["metadata"].(map[string]any)["productCard"].(map[string]any)
	imagesA := cardA["images"].([]any)
	if len(imagesA) != 1 || imagesA[0].(map[string]any)["id"] != "img-2" {
		t.Fatalf("expected empty slot compacted leaving only img-2, got %#v", imagesA)
	}
	activeA := cardA["activeImageIds"].([]any)
	if len(activeA) != 1 || activeA[0] != "img-2" {
		t.Fatalf("expected activeImageIds re-aligned to [img-2], got %#v", activeA)
	}

	// 场景 B：全部 2 张图均已被强删，应回退保留 1 个干净占位槽且 activeImageIds 为空。
	docAllPurged := json.RawMessage(`{
		"id": "canvas-prod-all",
		"title": "商品卡全部断链",
		"nodes": [
			{
				"id": "n-prod-2",
				"type": "product",
				"title": "全空商品",
				"metadata": {
					"productCard": {
						"name": "全空商品",
						"sellingPoints": [],
						"activeImageIds": ["img-a", "img-b"],
						"images": [
							{"id": "img-a", "angle": "front", "storageKey": "resource:res-gone-a", "previewUrl": "/api/resources/res-gone-a/file"},
							{"id": "img-b", "angle": "back", "storageKey": "resource:res-gone-b", "previewUrl": "/api/resources/res-gone-b/file"}
						]
					}
				}
			}
		],
		"connections": []
	}`)
	repairedB, err := RepairPurgedCanvasMediaOnSave(store, owner, docAllPurged, docAllPurged)
	if err != nil {
		t.Fatalf("RepairPurgedCanvasMediaOnSave all-purged failed: %v", err)
	}
	var parsedB map[string]any
	if err := json.Unmarshal(repairedB, &parsedB); err != nil {
		t.Fatal(err)
	}
	cardB := parsedB["nodes"].([]any)[0].(map[string]any)["metadata"].(map[string]any)["productCard"].(map[string]any)
	imagesB := cardB["images"].([]any)
	if len(imagesB) != 1 {
		t.Fatalf("expected 1 fallback placeholder slot when all purged, got %#v", imagesB)
	}
	slot0 := imagesB[0].(map[string]any)
	if slot0["storageKey"] != nil || slot0["previewUrl"] != nil {
		t.Fatalf("placeholder slot must have empty media fields, got %#v", slot0)
	}
	if activeB, ok := cardB["activeImageIds"].([]any); ok && len(activeB) != 0 {
		t.Fatalf("expected empty activeImageIds when no healthy image remains, got %#v", activeB)
	}
}
