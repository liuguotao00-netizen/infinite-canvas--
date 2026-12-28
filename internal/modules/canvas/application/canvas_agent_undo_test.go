package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
	"mfncanvas/internal/testutil/testdb"

	"gorm.io/gorm"
)

func TestApplyCanvasOperationsWithSnapshotAndUndoPreservesChatAndViewport(t *testing.T) {
	store := testdb.OpenTestDB(t)
	hub, cleanup := newPerfRealtimeHub(t)
	defer cleanup()

	projects := newCanvasSyncTestProjects(store)
	projects.Realtime = hub
	quotaCalled := 0
	projects.WithQuota = func(_ string, fn func() error) error {
		quotaCalled++
		return fn()
	}

	const owner = "user-agent-undo-1"
	const canvasID = "canvas-agent-undo-1"
	ctx := canvasSyncTestContext(owner)
	createSyncTestCanvas(t, projects, ctx, canvasID)

	// 初始画布包含 1 个文本节点与初始聊天记录。
	n1, _ := json.Marshal(map[string]any{
		"id": "n1", "type": "text", "title": "初始节点",
		"position": map[string]any{"x": 10, "y": 20},
		"metadata": map[string]any{"content": "初始正文"},
	})
	seedRes, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "seed-initial", BaseRevision: 1,
		Operations: []document.Operation{
			{Type: "create_node", Node: n1},
			{Type: "set_field", Field: "chatSessions", Value: json.RawMessage(`[{"id":"chat-old","messages":["hello"]}]`), BeforeValue: json.RawMessage(`null`)},
			{Type: "set_field", Field: "activeChatId", Value: json.RawMessage(`"chat-old"`), BeforeValue: json.RawMessage(`null`)},
			{Type: "set_field", Field: "viewport", Value: json.RawMessage(`{"x":0,"y":0,"k":1}`), BeforeValue: json.RawMessage(`null`)},
		},
	})
	if err != nil {
		t.Fatalf("seed canvas: %v", err)
	}

	// Agent 使用 ApplyCanvasOperationsWithSnapshot 添加节点并修改标题。
	agentNode, _ := json.Marshal(map[string]any{
		"id": "n-agent", "type": "image", "title": "Agent 新建图",
		"position": map[string]any{"x": 300, "y": 100},
		"metadata": map[string]any{"prompt": "cyberpunk"},
	})
	snap, err := projects.ApplyCanvasOperationsWithSnapshot(ctx, owner, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "agent-step-1", BaseRevision: seedRes.Revision,
		Operations: []document.Operation{
			{Type: "create_node", Node: agentNode},
			{Type: "set_field", Field: "title", Value: json.RawMessage(`"Agent 改过的标题"`), BeforeValue: json.RawMessage(`"同步测试"`)},
		},
	})
	if err != nil {
		t.Fatalf("ApplyCanvasOperationsWithSnapshot: %v", err)
	}
	if snap.BeforeSemanticOmitted || snap.BeforeSemanticJSON == "" {
		t.Fatalf("expected non-empty BeforeSemanticJSON: %+v", snap)
	}
	if !canvascap.IsValidSnapshotHash(snap.BeforeSnapshotHash) || !canvascap.IsValidSnapshotHash(snap.AfterSnapshotHash) {
		t.Fatalf("invalid snapshot hashes: %+v", snap)
	}
	if snap.BeforeSnapshotHash == snap.AfterSnapshotHash {
		t.Fatalf("before/after hashes must differ after canvas write")
	}

	// 在 Agent 写完之后，用户在聊天框发送新对话、缩放视口并打开侧栏（仅非语义字段变化，不改变 SnapshotHash）。
	chatRes, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "user-chat-after-agent", BaseRevision: snap.Revision,
		Operations: []document.Operation{
			{
				Type:        "set_field",
				Field:       "chatSessions",
				Value:       json.RawMessage(`[{"id":"chat-old","messages":["hello"]},{"id":"chat-latest","messages":["请帮我撤销刚刚那一步"]}]`),
				BeforeValue: json.RawMessage(`[{"id":"chat-old","messages":["hello"]}]`),
			},
			{Type: "set_field", Field: "activeChatId", Value: json.RawMessage(`"chat-latest"`), BeforeValue: json.RawMessage(`"chat-old"`)},
			{Type: "set_field", Field: "viewport", Value: json.RawMessage(`{"x":180,"y":-90,"k":1.75}`), BeforeValue: json.RawMessage(`{"x":0,"y":0,"k":1}`)},
			{Type: "set_field", Field: "sidePanel", Value: json.RawMessage(`{"open":true,"tab":"layers"}`), BeforeValue: json.RawMessage(`null`)},
		},
	})
	if err != nil {
		t.Fatalf("update non-semantic fields: %v", err)
	}

	observer, _, err := hub.Open(context.Background(), owner, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	drainRealtimeEvents(observer)

	quotaBeforeUndo := quotaCalled
	undoRes, err := projects.UndoCanvasSemanticSnapshot(
		ctx, owner, canvasID,
		snap.AfterSnapshotHash, snap.BeforeSnapshotHash, snap.BeforeSemanticJSON,
		nil,
	)
	if err != nil {
		t.Fatalf("UndoCanvasSemanticSnapshot failed: %v", err)
	}
	if quotaCalled != quotaBeforeUndo+1 {
		t.Fatalf("UndoCanvasSemanticSnapshot must acquire outer WithQuota lock, before=%d after=%d", quotaBeforeUndo, quotaCalled)
	}
	if undoRes.Revision != chatRes.Revision+1 {
		t.Fatalf("undo revision = %d, want %d", undoRes.Revision, chatRes.Revision+1)
	}
	if undoRes.CurrentSnapshotHash != snap.BeforeSnapshotHash {
		t.Fatalf("undo hash = %s, want %s", undoRes.CurrentSnapshotHash, snap.BeforeSnapshotHash)
	}
	if !waitInvalidate(t, observer) {
		t.Fatal("UndoCanvasSemanticSnapshot must broadcast realtime invalidate")
	}

	// 验证落库结果：语义内容完全回退，同时最新聊天记录/视口/侧栏完整保留！
	loaded, _, err := projects.CurrentUserCanvasProject(ctx, canvasID)
	if err != nil {
		t.Fatalf("reload canvas after undo: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(loaded, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["title"] != "同步测试" {
		t.Fatalf("title not restored: %v", doc["title"])
	}
	nodes := doc["nodes"].([]any)
	if len(nodes) != 1 || nodes[0].(map[string]any)["id"] != "n1" {
		t.Fatalf("nodes not restored cleanly: %#v", nodes)
	}
	if doc["activeChatId"] != "chat-latest" {
		t.Fatalf("undo overwrote activeChatId: %v", doc["activeChatId"])
	}
	sessions := doc["chatSessions"].([]any)
	if len(sessions) != 2 || sessions[1].(map[string]any)["id"] != "chat-latest" {
		t.Fatalf("undo lost latest chatSessions: %#v", doc["chatSessions"])
	}
	vp := doc["viewport"].(map[string]any)
	if vp["x"] != float64(180) || vp["k"] != 1.75 {
		t.Fatalf("undo overwrote viewport: %#v", vp)
	}
	if sp, ok := doc["sidePanel"].(map[string]any); !ok || sp["tab"] != "layers" {
		t.Fatalf("undo overwrote sidePanel: %#v", doc["sidePanel"])
	}

	// 验证强制记录了 before_restore 历史快照。
	var snapCount int64
	if err := store.Model(&canvasmodel.CanvasSnapshot{}).
		Where("owner_key = ? AND canvas_id = ? AND reason = ?", owner, canvasID, canvassvc.CanvasSnapshotReasonBeforeRestore).
		Count(&snapCount).Error; err != nil {
		t.Fatal(err)
	}
	if snapCount != 1 {
		t.Fatalf("expected 1 before_restore snapshot, got %d", snapCount)
	}
}

func TestUndoCanvasSemanticSnapshotConflictLeaseAndTamperProtection(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "user-agent-undo-guard"
	const canvasID = "canvas-agent-undo-guard"
	ctx := canvasSyncTestContext(owner)
	createSyncTestCanvas(t, projects, ctx, canvasID)

	nodeA, _ := json.Marshal(map[string]any{
		"id": "n-a", "type": "text", "title": "A",
		"position": map[string]any{"x": 0, "y": 0},
		"metadata": map[string]any{"content": "a"},
	})
	snap, err := projects.ApplyCanvasOperationsWithSnapshot(ctx, owner, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "agent-add-a", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: nodeA}},
	})
	if err != nil {
		t.Fatalf("agent write: %v", err)
	}

	// 1. 验签防篡改与非法哈希格式返回 400。
	var appErr *kernel.AppError
	if _, err := projects.UndoCanvasSemanticSnapshot(ctx, owner, canvasID, "not-a-hex", snap.BeforeSnapshotHash, snap.BeforeSemanticJSON, nil); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("invalid expectedHash must return 400, got %v", err)
	}
	if _, err := projects.UndoCanvasSemanticSnapshot(ctx, owner, canvasID, snap.AfterSnapshotHash, snap.BeforeSnapshotHash, `{"nodes":[{"id":"forged"}],"connections":[]}`, nil); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("tampered beforeSemanticJSON must return 400, got %v", err)
	}

	// 2. 活跃编辑租约拦截返回 409 canvas_edit_lease_conflict。
	lease, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{
		NodeID: "n-a", SessionID: "sess-editing", Action: "acquire",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projects.UndoCanvasSemanticSnapshot(ctx, owner, canvasID, snap.AfterSnapshotHash, snap.BeforeSnapshotHash, snap.BeforeSemanticJSON, nil); !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasEditLeaseConflict {
		t.Fatalf("active edit lease must block undo with 409 canvas_edit_lease_conflict, got %v", err)
	}
	if _, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{
		NodeID: "n-a", SessionID: "sess-editing", Token: lease.Token, Action: "release",
	}); err != nil {
		t.Fatal(err)
	}

	// 3. 用户手工移动节点后，双哈希 CAS 必须返回 409 canvas_snapshot_conflict 且保留用户手工修改。
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "user-manual-move", BaseRevision: snap.Revision,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n-a",
			Patch:  map[string]json.RawMessage{"position.x": json.RawMessage(`555`)},
			Before: map[string]json.RawMessage{"position.x": json.RawMessage(`0`)},
		}},
	}); err != nil {
		t.Fatalf("manual move: %v", err)
	}
	if _, err := projects.UndoCanvasSemanticSnapshot(ctx, owner, canvasID, snap.AfterSnapshotHash, snap.BeforeSnapshotHash, snap.BeforeSemanticJSON, nil); !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != canvassvc.ReasonCanvasSnapshotConflict {
		t.Fatalf("concurrent manual edit must return 409 canvas_snapshot_conflict, got %v", err)
	}
	loaded, _, err := projects.CurrentUserCanvasProject(ctx, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(loaded), `555`) {
		t.Fatalf("conflict undo must not overwrite user manual edit: %s", loaded)
	}
}

func TestApplyCanvasOperationsWithSnapshotOmitsOver1MiBAndRepairsPurgedOnUndo(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "user-agent-undo-edge"
	ctx := canvasSyncTestContext(owner)

	// 1. 超过 1 MiB 语义前像时置 BeforeSemanticOmitted=true 且 BeforeSemanticJSON 为空。
	const bigCanvas = "canvas-over-1mib"
	createSyncTestCanvas(t, projects, ctx, bigCanvas)
	hugeText := strings.Repeat("A", MaxCanvasSemanticSnapshotBytes+1024)
	hugeNode, _ := json.Marshal(map[string]any{
		"id": "n-huge", "type": "text", "title": "超大文本",
		"metadata": map[string]any{"content": hugeText},
	})
	seedBig, err := projects.ApplyCanvasOperations(ctx, bigCanvas, canvassvc.CanvasOperationsRequest{
		MutationID: "seed-huge", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: hugeNode}},
	})
	if err != nil {
		t.Fatalf("seed huge node: %v", err)
	}
	snapBig, err := projects.ApplyCanvasOperationsWithSnapshot(ctx, owner, bigCanvas, canvassvc.CanvasOperationsRequest{
		MutationID: "agent-after-huge", BaseRevision: seedBig.Revision,
		Operations: []document.Operation{{
			Type: "set_field", Field: "title", Value: json.RawMessage(`"改名"`), BeforeValue: json.RawMessage(`"同步测试"`),
		}},
	})
	if err != nil {
		t.Fatalf("ApplyCanvasOperationsWithSnapshot huge: %v", err)
	}
	if !snapBig.BeforeSemanticOmitted || snapBig.BeforeSemanticJSON != "" {
		t.Fatalf("expected BeforeSemanticOmitted=true and empty JSON for >1MiB snapshot, got omitted=%v len=%d", snapBig.BeforeSemanticOmitted, len(snapBig.BeforeSemanticJSON))
	}

	// 2. 前像引用的素材在撤销前被强删时，Undo 自动剥离断链而不复活已删资源、不报 409。
	const mediaCanvas = "canvas-undo-purged-media"
	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-undo-purge", UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "undo/purge.png", MimeType: "image/png", Size: 10,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{"asset-undo-purge": `{"id":"asset-undo-purge","data":{"storageKey":"resource:res-undo-purge"}}`}, nil
	}
	createSyncTestCanvas(t, projects, ctx, mediaCanvas)
	imgNode, _ := json.Marshal(map[string]any{
		"id": "n-img", "type": "image", "title": "旧图",
		"metadata": map[string]any{"assetId": "asset-undo-purge", "storageKey": "resource:res-undo-purge"},
	})
	seedMedia, err := projects.ApplyCanvasOperations(ctx, mediaCanvas, canvassvc.CanvasOperationsRequest{
		MutationID: "seed-media", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: imgNode}},
	})
	if err != nil {
		t.Fatal(err)
	}
	snapMedia, err := projects.ApplyCanvasOperationsWithSnapshot(ctx, owner, mediaCanvas, canvassvc.CanvasOperationsRequest{
		MutationID: "agent-del-img", BaseRevision: seedMedia.Revision,
		Operations: []document.Operation{{
			Type: "remove_node", ID: "n-img", Expected: imgNode,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 强删资源与素材。
	if err := store.Exec(`DELETE FROM resources WHERE id = ?`, "res-undo-purge").Error; err != nil {
		t.Fatal(err)
	}
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{}, nil
	}
	if _, err := projects.UndoCanvasSemanticSnapshot(ctx, owner, mediaCanvas, snapMedia.AfterSnapshotHash, snapMedia.BeforeSnapshotHash, snapMedia.BeforeSemanticJSON, nil); err != nil {
		t.Fatalf("undo with purged resource should strip stale link instead of failing: %v", err)
	}
	loadedMedia, _, err := projects.CurrentUserCanvasProject(ctx, mediaCanvas)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(loadedMedia), "res-undo-purge") {
		t.Fatalf("undo must not resurrect purged resource: %s", loadedMedia)
	}
}

func TestUndoCanvasSemanticSnapshotBlocksActiveAgentCleansRuntimeAndRebindsStaleAsset(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "user-agent-undo-busy-runtime"
	const canvasID = "canvas-agent-undo-busy-runtime"
	ctx := canvasSyncTestContext(owner)

	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-undo-alive-1", UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "undo/alive1.png", MimeType: "image/png", Size: 32,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{"asset-undo-alive-1": `{"id":"asset-undo-alive-1","data":{"storageKey":"resource:res-undo-alive-1"}}`}, nil
	}
	createSyncTestCanvas(t, projects, ctx, canvasID)

	// 前像节点带活跃运行态字段（taskId / deliveryReceipt / status=loading）与 assetId。
	imgNode, _ := json.Marshal(map[string]any{
		"id": "n-runtime", "type": "image", "title": "运行中图",
		"metadata": map[string]any{
			"assetId":         "asset-undo-alive-1",
			"storageKey":      "resource:res-undo-alive-1",
			"content":         "/api/resources/res-undo-alive-1/file",
			"status":          "loading",
			"taskId":          "stale-task-99",
			"taskStatus":      "running",
			"deliveryReceipt": map[string]any{"receiptKey": "rcpt-99"},
		},
	})
	seedRes, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "seed-runtime", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: imgNode}},
	})
	if err != nil {
		t.Fatalf("seed runtime node: %v", err)
	}
	snap, err := projects.ApplyCanvasOperationsWithSnapshot(ctx, owner, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "agent-rename-runtime", BaseRevision: seedRes.Revision,
		Operations: []document.Operation{{
			Type: "set_field", Field: "title", Value: json.RawMessage(`"Agent 改名"`), BeforeValue: json.RawMessage(`"同步测试"`),
		}},
	})
	if err != nil {
		t.Fatalf("agent rename: %v", err)
	}

	// 1. 活跃 Agent 存在时，事务内原子 checkBusyTx 守卫必须收到真实事务连接并返回 409 canvas_agent_busy。
	checkedInTx := false
	busyGuard := func(tx *gorm.DB) error {
		if tx == nil {
			t.Fatal("checkBusyTx must receive non-nil tx")
		}
		if _, isTx := tx.Statement.ConnPool.(gorm.TxCommitter); !isTx {
			t.Fatal("checkBusyTx must run inside active DB transaction")
		}
		checkedInTx = true
		return canvassvc.CheckCanvasAgentBusyTx(tx, owner, canvasID, func(_ *gorm.DB, _ string, _ []string) (map[string]canvassvc.CanvasAgentActivityView, error) {
			return map[string]canvassvc.CanvasAgentActivityView{
				canvasID: {RunID: "run-active-undo", Status: "running"},
			}, nil
		})
	}
	var appErr *kernel.AppError
	if _, err := projects.UndoCanvasSemanticSnapshot(ctx, owner, canvasID, snap.AfterSnapshotHash, snap.BeforeSnapshotHash, snap.BeforeSemanticJSON, busyGuard); !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasAgentBusy {
		t.Fatalf("active agent must block undo with 409 canvas_agent_busy, got %v", err)
	}
	if !checkedInTx {
		t.Fatal("expected checkBusyTx to execute inside undo transaction")
	}

	// 2. Agent 空闲后，模拟原 assetId 已删除但底层 resource 仍属本人 ready：
	// 验证独立深拷贝 beforeRepairDoc 与 candidateDoc 零共享污染，陈旧 assetId 自动清除且运行态键被 ResetClonedNodeRuntimeState 清理。
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{}, nil
	}
	if _, err := projects.UndoCanvasSemanticSnapshot(ctx, owner, canvasID, snap.AfterSnapshotHash, snap.BeforeSnapshotHash, snap.BeforeSemanticJSON, nil); err != nil {
		t.Fatalf("undo with stale assetId and runtime keys failed: %v", err)
	}
	loaded, _, err := projects.CurrentUserCanvasProject(ctx, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	text := string(loaded)
	for _, stripped := range []string{"stale-task-99", "deliveryReceipt", `"taskStatus"`, `"loading"`, "asset-undo-alive-1"} {
		if strings.Contains(text, stripped) {
			t.Fatalf("undo must clean runtime/stale key %s, got %s", stripped, text)
		}
	}
	if !strings.Contains(text, `"status":"success"`) || !strings.Contains(text, "resource:res-undo-alive-1") {
		t.Fatalf("undo must preserve ready resource and reset loading -> success: %s", text)
	}
}
