package application

import (
	"encoding/json"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
)

func seedRawCanvasVersion(t *testing.T, projects CanvasProjects, ownerKey, canvasID string, version canvasmodel.CanvasMediaVersion) {
	t.Helper()
	version.OwnerKey = ownerKey
	version.CanvasID = canvasID
	if version.NodeID == "" {
		version.NodeID = "n1"
	}
	if version.Source == "" {
		version.Source = canvassvc.CanvasMediaVersionSourceGenerate
	}
	if version.DedupKey == "" {
		version.DedupKey = "dedup-" + version.ID
	}
	if version.MediaFingerprint == "" {
		version.MediaFingerprint = "fp-" + version.ID
	}
	if version.MediaJSON == "" {
		version.MediaJSON = `{"content":"https://cdn.example/` + version.ID + `.png"}`
	}
	if err := canvasrepo.NewStore(projects.Store).CreateCanvasMediaVersionTx(projects.Store, &version); err != nil {
		t.Fatalf("seed version %s: %v", version.ID, err)
	}
}

// TestCanvasMediaVersionRejectsMissingNodeOrParentWithoutPersisting 校验决策 D3：
// 节点未上云或父版本不存在时直接返回 409 Conflict，绝不落库版本行、绝不分配版本号、绝不占用配额。
func TestCanvasMediaVersionRejectsMissingNodeOrParentWithoutPersisting(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-reject")
	const canvasID = "canvas-ver-reject"
	createSyncTestCanvas(t, projects, ctx, canvasID)

	// 1. 节点不存在：直接返回 409 且不写版本行、不写发号器。
	_, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "v-missing-node", NodeID: "node-not-saved", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/missing-node.png"}`), DedupKey: "v-missing-node",
	})
	requireReason(t, err, kernel.ReasonCanvasFieldConflict)

	var versionCount, counterCount int64
	if err := store.Model(&canvasmodel.CanvasMediaVersion{}).Where("canvas_id = ?", canvasID).Count(&versionCount).Error; err != nil || versionCount != 0 {
		t.Fatalf("missing node must not persist version row: count=%d err=%v", versionCount, err)
	}
	if err := store.Model(&canvasmodel.CanvasMediaVersionCounter{}).Where("canvas_id = ?", canvasID).Count(&counterCount).Error; err != nil || counterCount != 0 {
		t.Fatalf("missing node must not allocate counter: count=%d err=%v", counterCount, err)
	}

	// 2. 节点上云但父版本不存在：同样直接返回 409 且不写版本行、不写发号器。
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	_, err = projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "v-missing-parent", NodeID: "n1", ParentVersionID: "parent-not-registered",
		Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media:  json.RawMessage(`{"content":"https://cdn.example/missing-parent.png"}`), DedupKey: "v-missing-parent",
	})
	requireReason(t, err, kernel.ReasonCanvasFieldConflict)

	if err := store.Model(&canvasmodel.CanvasMediaVersion{}).Where("canvas_id = ?", canvasID).Count(&versionCount).Error; err != nil || versionCount != 0 {
		t.Fatalf("missing parent must not persist version row: count=%d err=%v", versionCount, err)
	}
	if err := store.Model(&canvasmodel.CanvasMediaVersionCounter{}).Where("canvas_id = ?", canvasID).Count(&counterCount).Error; err != nil || counterCount != 0 {
		t.Fatalf("missing parent must not allocate counter: count=%d err=%v", counterCount, err)
	}

	// 3. 按拓扑顺序先登记父版本再登记子版本：版本号从 1、2 连续分配，单条 WITH RECURSIVE 校验通过。
	parent, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "v-parent", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/parent.png"}`), DedupKey: "v-parent",
	})
	if err != nil || parent.Number != 1 {
		t.Fatalf("register parent: %+v err=%v", parent, err)
	}
	child, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "v-child", NodeID: "n1", ParentVersionID: "v-parent", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/child.png"}`), DedupKey: "v-child",
	})
	if err != nil || child.Number != 2 || child.ParentVersionID != "v-parent" {
		t.Fatalf("register child: %+v err=%v", child, err)
	}
}

// TestCanvasMediaVersionRecursiveAncestorChainValidation 验证 WITH RECURSIVE 祖先链单次 SQL 回溯：
// 深链正常通过、断裂祖先链与成环数据均被拒绝。
func TestCanvasMediaVersionRecursiveAncestorChainValidation(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-chain")
	const canvasID = "canvas-ver-chain"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)

	prevID := ""
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("chain-%02d", i)
		rec, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
			ID: id, NodeID: "n1", ParentVersionID: prevID, Source: canvassvc.CanvasMediaVersionSourceGenerate,
			Media: json.RawMessage(`{"content":"https://cdn.example/` + id + `.png"}`), DedupKey: id,
		})
		if err != nil || rec.Number != i+1 {
			t.Fatalf("create chain %d: %+v err=%v", i, rec, err)
		}
		prevID = id
	}

	// 验证单条 SQL 返回完整 20 跳祖先链。
	chain, err := canvasrepo.NewStore(store).GetCanvasMediaVersionAncestorChainTx(store, "user-ver-chain", canvasID, prevID, 512)
	if err != nil || len(chain) != 20 {
		t.Fatalf("ancestor chain len=%d err=%v", len(chain), err)
	}

	// 若底层存在坏环，新增子版本挂到环上必须被 409 拒绝且不死循环。
	if err := store.Model(&canvasmodel.CanvasMediaVersion{}).
		Where("owner_key = ? AND canvas_id = ? AND id = ?", "user-ver-chain", canvasID, "chain-00").
		Update("parent_version_id", "chain-02").Error; err != nil {
		t.Fatal(err)
	}
	_, err = projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "after-cycle", NodeID: "n1", ParentVersionID: "chain-02", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/after-cycle.png"}`), DedupKey: "after-cycle",
	})
	requireReason(t, err, kernel.ReasonCanvasFieldConflict)
}
