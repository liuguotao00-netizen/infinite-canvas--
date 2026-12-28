package application

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
)

// TestPurgedAssetGetCanvasThenPatchAndRemoveNodeZeroConflict 验证 RC-09 核心契约：
// 强删素材后 GET 画布不做内存改写（零基线漂移），随后客户端基于 GET 快照发起
// patch_node 与 remove_node 均一次 200 成功、零 409 冲突，且保存时自动剥离历史断链。
func TestPurgedAssetGetCanvasThenPatchAndRemoveNodeZeroConflict(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "owner-rc09-purge"
	ctx := canvasSyncTestContext(owner)
	now := time.Now().UTC()

	// 创建两个就绪资源：res-purged（稍后强删）与 res-keep（保留）。
	resRepo := storagerepository.NewStore(store)
	for _, id := range []string{"res-purged", "res-keep"} {
		if err := resRepo.CreateResource(&storagedto.Resource{
			ID: id, UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "rc09/" + id + ".png", MimeType: "image/png", Size: 16,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed resource %s: %v", id, err)
		}
	}

	// 配置测试素材表投影，使初始建节点通过媒体归属校验。
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{
			"asset-purged": `{"id":"asset-purged","data":{"storageKey":"resource:res-purged"}}`,
			"asset-keep":   `{"id":"asset-keep","data":{"storageKey":"resource:res-keep"}}`,
		}, nil
	}

	// 场景 A：强删素材 -> GET 画布 -> patch_node 一次成功（零 409）且保存后剥离历史断链。
	const canvasPatch = "canvas-rc09-patch"
	createSyncTestCanvas(t, projects, ctx, canvasPatch)
	nodePurged := json.RawMessage(`{"id":"n-purged","type":"image","title":"被强删图","metadata":{"assetId":"asset-purged","storageKey":"resource:res-purged","content":"/api/resources/res-purged/file","status":"completed"}}`)
	nodeKeep := json.RawMessage(`{"id":"n-keep","type":"image","title":"正常图","metadata":{"assetId":"asset-keep","storageKey":"resource:res-keep","content":"/api/resources/res-keep/file"}}`)
	if _, err := projects.ApplyCanvasOperations(ctx, canvasPatch, canvassvc.CanvasOperationsRequest{
		MutationID: "seed-nodes-patch", BaseRevision: 1,
		Operations: []document.Operation{
			{Type: "create_node", Node: nodePurged},
			{Type: "create_node", Node: nodeKeep},
		},
	}); err != nil {
		t.Fatalf("seed nodes for patch: %v", err)
	}

	// 场景 B：强删素材 -> GET 画布 -> remove_node 一次成功（零 409）。
	const canvasRemove = "canvas-rc09-remove"
	createSyncTestCanvas(t, projects, ctx, canvasRemove)
	if _, err := projects.ApplyCanvasOperations(ctx, canvasRemove, canvassvc.CanvasOperationsRequest{
		MutationID: "seed-nodes-remove", BaseRevision: 1,
		Operations: []document.Operation{
			{Type: "create_node", Node: nodePurged},
			{Type: "create_node", Node: nodeKeep},
		},
	}); err != nil {
		t.Fatalf("seed nodes for remove: %v", err)
	}

	// 模拟强删素材：直接删除 res-purged 资源行并从素材库移除 asset-purged。
	if err := store.Exec(`DELETE FROM resources WHERE id = ?`, "res-purged").Error; err != nil {
		t.Fatalf("purge res-purged: %v", err)
	}
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{
			"asset-keep": `{"id":"asset-keep","data":{"storageKey":"resource:res-keep"}}`,
		}, nil
	}

	// A.1) GET 画布必须返回未改写的持久化原文（含原 storageKey），确保前端基线与服务端一致。
	loadedPatch, metaPatch, err := projects.CurrentUserCanvasProject(ctx, canvasPatch)
	if err != nil {
		t.Fatalf("GET canvasPatch: %v", err)
	}
	if !strings.Contains(string(loadedPatch), "res-purged") {
		t.Fatalf("GET must NOT mutate persisted payload in memory, got: %s", loadedPatch)
	}

	// A.2) 基于 GET 快照发起 patch_node 更新 n-purged 标题（零 409），保存时自动剥离旧断链。
	patchRes, err := projects.ApplyCanvasOperations(ctx, canvasPatch, canvassvc.CanvasOperationsRequest{
		MutationID: "patch-after-purge", BaseRevision: metaPatch.Revision,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n-purged",
			Patch:  map[string]json.RawMessage{"title": json.RawMessage(`"改名后"`)},
			Before: map[string]json.RawMessage{"title": json.RawMessage(`"被强删图"`)},
		}},
	})
	if err != nil {
		t.Fatalf("patch_node after asset purge must succeed with zero 409, got err=%v", err)
	}
	if !patchRes.Repaired || len(patchRes.Project) == 0 {
		t.Fatalf("repaired save must set Repaired=true and include full Project: %+v", patchRes)
	}
	if strings.Contains(string(patchRes.Project), "res-purged") {
		t.Fatalf("RepairPurgedCanvasMediaOnSave should strip stale res-purged on save, got: %s", patchRes.Project)
	}

	// B.1) GET canvasRemove 并直接取出 n-purged 对象作为 remove_node.Expected。
	loadedRemove, metaRemove, err := projects.CurrentUserCanvasProject(ctx, canvasRemove)
	if err != nil {
		t.Fatalf("GET canvasRemove: %v", err)
	}
	var doc struct {
		Nodes []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(loadedRemove, &doc); err != nil || len(doc.Nodes) < 1 {
		t.Fatalf("unmarshal loadedRemove failed: %v", err)
	}
	// B.2) 直接 remove_node 一次成功（零 409）；常规快路径省略 Project，查库核验 n-purged 已物理移除。
	removeRes, err := projects.ApplyCanvasOperations(ctx, canvasRemove, canvassvc.CanvasOperationsRequest{
		MutationID: "remove-after-purge", BaseRevision: metaRemove.Revision,
		Operations: []document.Operation{{
			Type: "remove_node", ID: "n-purged", Expected: doc.Nodes[0],
		}},
	})
	if err != nil {
		t.Fatalf("remove_node after asset purge must succeed with zero 409, got err=%v", err)
	}
	if len(removeRes.Project) != 0 || removeRes.Merged || removeRes.Repaired {
		t.Fatalf("fast path remove_node should omit Project: %+v", removeRes)
	}
	afterRemove, _, err := projects.CurrentUserCanvasProject(ctx, canvasRemove)
	if err != nil {
		t.Fatalf("load canvasRemove after remove: %v", err)
	}
	if strings.Contains(string(afterRemove), "n-purged") {
		t.Fatalf("n-purged should be removed, got: %s", afterRemove)
	}
}
