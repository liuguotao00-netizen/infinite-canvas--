package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/testutil/testdb"
)

// TestCloneSharedCanvasStripsOrphanEditGenerationTypeAndVideoDraft 验证 P1-1：
//  1. 跨账号克隆后，因 references/mask 已被白名单剥离，无 references 支撑的 generationType="edit" 必须删除，
//     而 generationType="generation" 正常保留；
//  2. 跨账号克隆副本必须彻底清理全部 videoDraft* 字段（即使公开视图投影了只读 draft_ready 徽标），
//     避免克隆用户看到原作者样片任务的无效升级条或永久锁死态。
func TestCloneSharedCanvasStripsOrphanEditGenerationTypeAndVideoDraft(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const sourceOwner = "owner-share-clean-src"
	const targetOwner = "owner-share-clean-dst"
	const sourceID = "canvas-share-clean-src"

	seedReadyResourceForCanvasTest(t, store, sourceOwner, "res-edit-1", "src/edit1.png")
	seedReadyResourceForCanvasTest(t, store, sourceOwner, "res-gen-1", "src/gen1.png")
	seedReadyResourceForCanvasTest(t, store, sourceOwner, "res-draft-vid-1", "src/draft1.mp4")

	now := time.Now().UTC().Format(time.RFC3339Nano)
	sourceData := `{
		"id":"` + sourceID + `",
		"title":"跨账号克隆净化测试",
		"nodes":[
			{
				"id":"img-edit",
				"type":"image",
				"title":"局部编辑图",
				"metadata":{
					"storageKey":"resource:res-edit-1",
					"generationType":"edit",
					"imageResolution":"2k",
					"imageOutputFormat":"png",
					"references":["ref-node-1"],
					"mask":"resource:res-mask-1"
				}
			},
			{
				"id":"img-gen",
				"type":"image",
				"title":"普通生图",
				"metadata":{
					"storageKey":"resource:res-gen-1",
					"generationType":"generation",
					"imageResolution":"1k"
				}
			},
			{
				"id":"vid-draft",
				"type":"video",
				"title":"已就绪样片视频",
				"metadata":{
					"storageKey":"resource:res-draft-vid-1",
					"status":"success",
					"mode":"std",
					"negativePrompt":"blur",
					"taskBackend":"account",
					"videoDraft":true,
					"videoDraftStage":"draft_ready",
					"videoDraftSourceTaskId":"task-author-draft-1",
					"videoDraftResolution":"1080p",
					"videoDraftError":"prev-err",
					"videoDraftReferenceOnly":true
				}
			}
		],
		"connections":[]
	}`
	if _, err := canvasrepo.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
		OwnerKey: sourceOwner, ID: sourceID, ProjectData: sourceData, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	shareStatus, err := CreateCanvasShare(store, sourceOwner, sourceID, CanvasShareRequest{ExpiresDays: 7})
	if err != nil {
		t.Fatal(err)
	}

	idMap := map[string]string{
		"res-edit-1":      "res-dst-edit-1",
		"res-gen-1":       "res-dst-gen-1",
		"res-draft-vid-1": "res-dst-draft-vid-1",
	}
	deps := CanvasShareCloneDeps{
		CanvasDuplicateDeps: CanvasDuplicateDeps{
			AdmitSaveTx: func(_ *gorm.DB, _, _ string, _ int64, _ bool) error { return nil },
		},
		CloneResource: func(_ context.Context, _, dstUser, srcResID string) (string, error) {
			newID := idMap[srcResID]
			seedReadyResourceForCanvasTest(t, store, dstUser, newID, "dst/"+newID)
			return newID, nil
		},
	}

	summary, err := CloneSharedCanvasProject(context.Background(), store, deps, targetOwner, targetOwner, shareStatus.Token)
	if err != nil {
		t.Fatalf("CloneSharedCanvasProject failed: %v", err)
	}
	cloned, found, err := canvasrepo.NewStore(store).FindUserCanvasProject(targetOwner, summary.ID)
	if err != nil || !found {
		t.Fatalf("cloned project missing: found=%v err=%v", found, err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(cloned.ProjectData), &doc); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, rawNode := range doc["nodes"].([]any) {
		node := rawNode.(map[string]any)
		byID[canvasStringValue(node["id"])] = node["metadata"].(map[string]any)
	}

	// img-edit：失去 references 后 generationType="edit" 必须删除，同时保留静态创作参数。
	editMeta := byID["img-edit"]
	if _, exists := editMeta["generationType"]; exists {
		t.Fatalf("cloned edit node without references must strip generationType, got %#v", editMeta)
	}
	if editMeta["imageResolution"] != "2k" || editMeta["imageOutputFormat"] != "png" {
		t.Fatalf("cloned edit node should retain static params, got %#v", editMeta)
	}

	// img-gen：普通 generationType="generation" 正常保留。
	genMeta := byID["img-gen"]
	if genMeta["generationType"] != "generation" || genMeta["imageResolution"] != "1k" {
		t.Fatalf("cloned generation node should keep generationType=generation, got %#v", genMeta)
	}

	// vid-draft：克隆副本上彻底清理全部 videoDraft* 与 taskBackend，保留无敏感静态参数。
	vidMeta := byID["vid-draft"]
	for _, cleared := range []string{
		"videoDraft", "videoDraftStage", "videoDraftSourceTaskId",
		"videoDraftResolution", "videoDraftError", "videoDraftReferenceOnly", "taskBackend",
	} {
		if _, exists := vidMeta[cleared]; exists {
			t.Fatalf("cloned video node must clear %q, got %#v", cleared, vidMeta)
		}
	}
	if vidMeta["mode"] != "std" || vidMeta["negativePrompt"] != "blur" || vidMeta["status"] != "success" {
		t.Fatalf("cloned video node should retain static params and success status, got %#v", vidMeta)
	}
}

// TestPublicShareStripsSourceCardRevisionAndClonedAnchorBindings 验证（无需 PG）：
//  1. isPublicCanvasMetadataKey 已移除孤立的 sourceCardRevision；
//  2. syncClonedMediaNodeBindings 对 character 与 product 节点正确从重写后的 /api/resources/<newId>/file
//     回填 outfits[].storageKey、voiceSampleResourceKey、images[].storageKey，并清理断链空槽位 activeImageIds。
func TestPublicShareStripsSourceCardRevisionAndClonedAnchorBindings(t *testing.T) {
	if isPublicCanvasMetadataKey("sourceCardRevision") {
		t.Fatal("sourceCardRevision must be removed from public share metadata allowlist")
	}

	// 1) character 节点回填 outfits[].storageKey 与 voiceSampleResourceKey
	charMeta := map[string]any{
		"characterCard": map[string]any{
			"name":             "林晓晴",
			"voiceSampleUrl":   "/api/resources/res-new-voice/file",
			"selectedOutfitId": "o1",
			"outfits": []any{
				map[string]any{"id": "o1", "label": "日常", "previewUrl": "/api/resources/res-new-outfit-1/file"},
				map[string]any{"id": "o2", "label": "外链", "previewUrl": "https://cdn.example.com/o2.png"},
			},
		},
	}
	syncClonedMediaNodeBindings(map[string]any{"id": "n-char", "type": "character"}, charMeta)
	charCard := charMeta["characterCard"].(map[string]any)
	if charCard["voiceSampleResourceKey"] != "resource:res-new-voice" {
		t.Fatalf("voiceSampleResourceKey = %v, want resource:res-new-voice", charCard["voiceSampleResourceKey"])
	}
	outfits := charCard["outfits"].([]any)
	firstOutfit := outfits[0].(map[string]any)
	secondOutfit := outfits[1].(map[string]any)
	if len(outfits) != 2 || firstOutfit["storageKey"] != "resource:res-new-outfit-1" {
		t.Fatalf("unexpected cloned outfits: %#v", outfits)
	}
	if _, hasKey := secondOutfit["storageKey"]; hasKey {
		t.Fatalf("external url outfit must not synthesize storageKey: %#v", secondOutfit)
	}

	// 2) product 节点回填 images[].storageKey 并清理断链空槽位的 activeImageIds
	prodMeta := map[string]any{
		"productCard": map[string]any{
			"name":           "极光榨汁杯",
			"activeImageIds": []any{"img-ok", "img-broken", "img-nonexistent"},
			"images": []any{
				map[string]any{"id": "img-ok", "angle": "front", "previewUrl": "/api/resources/res-new-prod-1/file"},
				map[string]any{"id": "img-broken", "angle": "side"},
			},
		},
	}
	syncClonedMediaNodeBindings(map[string]any{"id": "n-prod", "type": "product"}, prodMeta)
	prodCard := prodMeta["productCard"].(map[string]any)
	images := prodCard["images"].([]any)
	firstImage := images[0].(map[string]any)
	if len(images) != 2 || firstImage["storageKey"] != "resource:res-new-prod-1" {
		t.Fatalf("unexpected cloned product images: %#v", images)
	}
	activeIDs := prodCard["activeImageIds"].([]any)
	if len(activeIDs) != 1 || activeIDs[0] != "img-ok" {
		t.Fatalf("expected activeImageIds=[img-ok] after pruning broken slot, got %#v", activeIDs)
	}
}
