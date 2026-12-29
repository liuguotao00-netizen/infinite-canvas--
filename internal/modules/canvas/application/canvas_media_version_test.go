package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
)

func seedCanvasNodeForVersion(t *testing.T, projects CanvasProjects, ctx context.Context, canvasID, nodeID string, baseRevision int64) int64 {
	t.Helper()
	node, _ := json.Marshal(map[string]any{
		"id": nodeID, "type": "image", "title": "图",
		"metadata": map[string]any{"content": "https://cdn.example/" + nodeID + ".png"},
	})
	result, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "node-" + nodeID, BaseRevision: baseRevision,
		Operations: []document.Operation{{Type: "create_node", Node: node}},
	})
	if err != nil {
		t.Fatalf("seed node: %v", err)
	}
	return result.Revision
}

func TestCanvasMediaVersionsPaginationBranchDedupAndPermission(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-1")
	const canvasID = "canvas-ver-1"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n2", 2)

	media := json.RawMessage(`{"content":"https://cdn.example/v1.png","naturalWidth":1024,"naturalHeight":768}`)
	create := func(id, nodeID, parent, dedup string) (canvassvc.CanvasMediaVersionRecord, error) {
		return projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
			ID: id, NodeID: nodeID, ParentVersionID: parent, Source: canvassvc.CanvasMediaVersionSourceGenerate,
			Media: media, Generation: json.RawMessage(`{"prompt":"测试","model":"m"}`),
			InputSnapshot: json.RawMessage(`{"prompt":"测试"}`), Receipt: json.RawMessage(`{"taskId":"task-1","outputIndex":0}`), DedupKey: dedup,
		})
	}
	v1, err := create("v1", "n1", "", "")
	if err != nil || v1.Number != 1 || v1.ParentVersionID != "" {
		t.Fatalf("v1: %+v err=%v", v1, err)
	}
	v2, err := create("v2", "n1", "v1", "branch-v2")
	if err != nil || v2.Number != 2 || v2.ParentVersionID != "v1" {
		t.Fatalf("v2: %+v err=%v", v2, err)
	}
	// 同去重键重放幂等返回原版本，不新增版本号。
	replay, err := create("v2", "n1", "v1", "branch-v2")
	if err != nil || replay.ID != "v2" || replay.Number != 2 {
		t.Fatalf("dedup replay: %+v err=%v", replay, err)
	}
	// 相同媒体来自不同创作（不同 ID/去重键）仍保留独立来源版本。
	v3, err := create("v3", "n1", "v1", "other-creation")
	if err != nil || v3.Number != 3 || v3.ParentVersionID != "v1" {
		t.Fatalf("different creation same media: %+v err=%v", v3, err)
	}
	// 父版本必须属于同一节点。
	if _, err := create("bad-parent", "n2", "v1", "bad-parent"); err == nil {
		t.Fatal("expected cross-node parent rejected")
	}
	// 自身作为父版本拒绝。
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "self", NodeID: "n1", ParentVersionID: "self", Source: "generate", Media: media,
	}); err == nil {
		t.Fatal("expected self parent rejected")
	}
	if err := canvassvc.CanvasMediaVersionDetectCycle("v1", []string{"v3", "v2", "v1"}); err == nil {
		t.Fatal("expected cycle detected")
	}

	// 分页：按版本号倒序，每页 2 条，共 3 条。
	page1, err := projects.ListCanvasMediaVersions(ctx, canvasID, "n1", 1, 2)
	if err != nil || page1.Total != 3 || len(page1.Items) != 2 || !page1.HasMore || page1.Items[0].Number != 3 || page1.Items[1].Number != 2 {
		t.Fatalf("page1: %+v err=%v", page1, err)
	}
	page2, err := projects.ListCanvasMediaVersions(ctx, canvasID, "n1", 2, 2)
	if err != nil || page2.Total != 3 || len(page2.Items) != 1 || page2.HasMore || page2.Items[0].ID != "v1" {
		t.Fatalf("page2: %+v err=%v", page2, err)
	}
	if len(page1.Items[0].Media) == 0 || len(page1.Items[0].Generation) == 0 || len(page1.Items[0].InputSnapshot) == 0 || len(page1.Items[0].Receipt) == 0 {
		t.Fatalf("version record missing snapshots: %+v", page1.Items[0])
	}

	// 其他账号不能读取/删除/登记。
	otherCtx := canvasSyncTestContext("user-ver-other")
	if _, err := projects.ListCanvasMediaVersions(otherCtx, canvasID, "n1", 1, 20); err == nil {
		t.Fatal("expected other user list denied")
	}
	if err := projects.DeleteCanvasMediaVersion(otherCtx, canvasID, "v3"); err == nil {
		t.Fatal("expected other user delete denied")
	}
	if _, err := projects.CreateCanvasMediaVersion(otherCtx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{ID: "x", NodeID: "n1", Source: "generate", Media: media}); err == nil {
		t.Fatal("expected other user create denied")
	}

	// 当前选中版本与存在子分支的版本禁止删除；叶子历史版本可删除。
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "select-v2", BaseRevision: 3,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.currentMediaVersionId": json.RawMessage(`"v2"`)},
			Before: map[string]json.RawMessage{"metadata.currentMediaVersionId": json.RawMessage(`null`)},
		}},
	}); err != nil {
		t.Fatalf("select v2: %v", err)
	}
	var appErr *kernel.AppError
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "v2"); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("expected current version delete conflict, got %v", err)
	}
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "v1"); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("expected parent with children delete conflict, got %v", err)
	}
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "v3"); err != nil {
		t.Fatalf("delete leaf version: %v", err)
	}
	// 删除版本只移除版本记录，不删除画布节点与文档内容。
	project, found, err := canvasrepo.NewStore(store).FindUserCanvasProject("user-ver-1", canvasID)
	if err != nil || !found || !canvassvc.CanvasProjectNodeExists(project.ProjectData, "n1") {
		t.Fatalf("canvas node must remain after version delete: %v", err)
	}
}

func TestCanvasMediaVersionRejectsMissingResourceAndIsRetainedByStorageReferences(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-2")
	const canvasID = "canvas-ver-2"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	_, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "bad-resource", NodeID: "n1", Source: "generate",
		Media: json.RawMessage(`{"storageKey":"resource:missing-resource","content":"https://cdn.example/missing.png"}`),
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasResourcesMissing {
		t.Fatalf("expected missing resource rejected, got %v", err)
	}

	// 版本表引用参与存储对象引用查询，避免旧版本资源被回收。
	repo := canvasrepo.NewStore(store)
	if err := repo.CreateCanvasMediaVersionTx(store, &canvasmodel.CanvasMediaVersion{
		ID: "ver-ref", OwnerKey: "user-ver-2", CanvasID: canvasID, NodeID: "n1", VersionNumber: 1,
		Source: "generate", DedupKey: "ver-ref", MediaFingerprint: "fp",
		MediaJSON: `{"storageKey":"resource:res-ver-9","content":"https://cdn.example/res-ver-9.png"}`,
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	refsByID, err := storagesvc.ListStructuredStorageReferencesBatch(store, []string{"res-ver-9"})
	if err != nil {
		t.Fatal(err)
	}
	refs := refsByID["res-ver-9"]
	foundRef := false
	for _, ref := range refs {
		if ref.Kind == "画布版本" && ref.ID == "ver-ref" {
			foundRef = true
		}
	}
	if !foundRef {
		t.Fatalf("expected canvas version storage reference, got %+v", refs)
	}
}

func TestCanvasMediaVersionCandidatesPersistAndValidate(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-candidates")
	const canvasID = "canvas-ver-candidates"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	media := json.RawMessage(`{"content":"https://cdn.example/v1.png"}`)
	candidates := json.RawMessage(`[{"outputIndex":0,"label":"候选1","media":{"content":"https://cdn.example/v1.png"}},{"outputIndex":1,"label":"候选2","media":{"content":"https://cdn.example/v2.png"}}]`)
	record, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "vc1", NodeID: "n1", Source: "generate", Media: media, Candidates: candidates, DedupKey: "vc1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(record.Candidates) == 0 {
		t.Fatalf("candidates not persisted: %+v", record)
	}
	page, err := projects.ListCanvasMediaVersions(ctx, canvasID, "n1", 1, 20)
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Candidates) == 0 {
		t.Fatalf("candidates not returned by list: %+v err=%v", page, err)
	}
	duplicate := json.RawMessage(`[{"outputIndex":0,"media":{"content":"https://cdn.example/v1.png"}},{"outputIndex":0,"media":{"content":"https://cdn.example/v2.png"}}]`)
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "vc2", NodeID: "n1", Source: "generate", Media: media, Candidates: duplicate,
	}); err == nil {
		t.Fatal("duplicate candidate outputIndex should be rejected")
	}
	missing := json.RawMessage(`[{"outputIndex":0,"media":{"storageKey":"resource:missing-ver-candidate"}}]`)
	_, err = projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "vc3", NodeID: "n1", Source: "generate", Media: media, Candidates: missing,
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasResourcesMissing {
		t.Fatalf("missing candidate resource should be rejected: %v", err)
	}
	repo := canvasrepo.NewStore(store)
	if err := repo.CreateCanvasMediaVersionTx(store, &canvasmodel.CanvasMediaVersion{
		ID: "ver-cand-ref", OwnerKey: "user-ver-candidates", CanvasID: canvasID, NodeID: "n1", VersionNumber: 2,
		Source: "generate", DedupKey: "ver-cand-ref", MediaFingerprint: "fp",
		MediaJSON: `{"storageKey":"resource:main-cand"}`, CandidatesJSON: `[{"outputIndex":0,"media":{"storageKey":"resource:res-cand-9"}}]`,
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	refsByID, err := storagesvc.ListStructuredStorageReferencesBatch(store, []string{"res-cand-9"})
	if err != nil {
		t.Fatal(err)
	}
	refs := refsByID["res-cand-9"]
	found := false
	for _, ref := range refs {
		if ref.Kind == "画布版本" && ref.ID == "ver-cand-ref" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected candidate resource retained by version reference, got %+v", refs)
	}
}

// TestCanvasMediaVersionRejectsForeignOrMissingResourcesInAllFiveJSONFields 验证 P1-2 安全修复：
// CreateCanvasMediaVersion 使用与仓储层 100% 同源的资源提取规则校验全部 5 个 JSON 字段
// （media/candidates/generation/inputSnapshot/receipt），拦截填他人或不存在 resource:<id> 阻断他人资源 GC 的漏洞。
func TestCanvasMediaVersionRejectsForeignOrMissingResourcesInAllFiveJSONFields(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const attacker = "user-ver-sec-attacker"
	const victim = "user-ver-sec-victim"
	const canvasID = "canvas-ver-sec"
	ctx := canvasSyncTestContext(attacker)
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)

	now := time.Now().UTC()
	for _, seed := range []struct {
		id    string
		owner string
	}{
		{"res-own-main", attacker},
		{"res-own-cand", attacker},
		{"res-own-gen", attacker},
		{"res-own-snap", attacker},
		{"res-own-rcpt", attacker},
		{"res-victim-secret", victim},
	} {
		if err := store.Table("resources").Create(map[string]any{
			"id": seed.id, "user_id": seed.owner, "kind": "image", "status": "ready",
			"provider": "local", "object_key": "sec/" + seed.id + ".png", "mime_type": "image/png", "size": 16,
			"created_at": now, "updated_at": now,
		}).Error; err != nil {
			t.Fatalf("seed resource %s: %v", seed.id, err)
		}
	}

	validMedia := json.RawMessage(`{"storageKey":"resource:res-own-main","content":"/api/resources/res-own-main/file"}`)

	attackCases := []struct {
		name string
		req  canvassvc.CanvasMediaVersionCreateRequest
	}{
		{
			name: "foreign_resource_in_media_nested_field",
			req: canvassvc.CanvasMediaVersionCreateRequest{
				ID: "atk-media", NodeID: "n1", Source: "generate",
				Media: json.RawMessage(`{"storageKey":"resource:res-own-main","extra":{"ref":"resource:res-victim-secret"}}`),
			},
		},
		{
			name: "foreign_resource_in_candidates",
			req: canvassvc.CanvasMediaVersionCreateRequest{
				ID: "atk-cand", NodeID: "n1", Source: "generate",
				Media:      validMedia,
				Candidates: json.RawMessage(`[{"outputIndex":0,"media":{"storageKey":"resource:res-own-cand","note":"/api/resources/res-victim-secret/file"}}]`),
			},
		},
		{
			name: "foreign_resource_in_generation",
			req: canvassvc.CanvasMediaVersionCreateRequest{
				ID: "atk-gen", NodeID: "n1", Source: "generate",
				Media:      validMedia,
				Generation: json.RawMessage(`{"prompt":"看图 resource:res-victim-secret","model":"m1"}`),
			},
		},
		{
			name: "foreign_resource_in_input_snapshot_resourceId",
			req: canvassvc.CanvasMediaVersionCreateRequest{
				ID: "atk-snap-id", NodeID: "n1", Source: "generate",
				Media:         validMedia,
				InputSnapshot: json.RawMessage(`{"fingerprint":"fp","entries":[{"role":"reference","resourceId":"res-victim-secret"}]}`),
			},
		},
		{
			name: "missing_resource_in_input_snapshot",
			req: canvassvc.CanvasMediaVersionCreateRequest{
				ID: "atk-snap-missing", NodeID: "n1", Source: "generate",
				Media:         validMedia,
				InputSnapshot: json.RawMessage(`{"fingerprint":"fp","entries":[{"role":"mask","text":"resource:res-does-not-exist"}]}`),
			},
		},
		{
			name: "foreign_resource_in_receipt_resourceKey",
			req: canvassvc.CanvasMediaVersionCreateRequest{
				ID: "atk-rcpt", NodeID: "n1", Source: "generate",
				Media:   validMedia,
				Receipt: json.RawMessage(`{"receiptKey":"rk1","resourceKey":"res-victim-secret"}`),
			},
		},
	}

	for _, tc := range attackCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := projects.CreateCanvasMediaVersion(ctx, canvasID, tc.req)
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasResourcesMissing {
				t.Fatalf("%s: expected canvas_resources_missing, got %v", tc.name, err)
			}
		})
	}

	// 确认受害者资源绝未被恶意写入 resource_references 阻断 GC。
	victimRefs, err := storagesvc.ListStructuredStorageReferencesBatch(store, []string{"res-victim-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if len(victimRefs["res-victim-secret"]) != 0 {
		t.Fatalf("victim resource must have zero references from attacker versions, got %+v", victimRefs["res-victim-secret"])
	}

	// 全部 5 个字段引用本用户 ready 资源时应登记成功。
	okRec, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-own-all-5", NodeID: "n1", Source: "generate",
		Media:         validMedia,
		Candidates:    json.RawMessage(`[{"outputIndex":0,"media":{"storageKey":"resource:res-own-cand"}}]`),
		Generation:    json.RawMessage(`{"prompt":"ref resource:res-own-gen"}`),
		InputSnapshot: json.RawMessage(`{"entries":[{"resourceId":"res-own-snap"}]}`),
		Receipt:       json.RawMessage(`{"resourceKey":"res-own-rcpt"}`),
	})
	if err != nil || okRec.ID != "ver-own-all-5" {
		t.Fatalf("valid owned resources across all 5 fields should succeed: rec=%+v err=%v", okRec, err)
	}
}
