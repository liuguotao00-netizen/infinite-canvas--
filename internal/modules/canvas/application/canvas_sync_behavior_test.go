package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

type canvasSyncTestOwnerKey struct{}

func canvasSyncTestContext(owner string) context.Context {
	return context.WithValue(context.Background(), canvasSyncTestOwnerKey{}, owner)
}

func newCanvasSyncTestProjects(store *gorm.DB) CanvasProjects {
	return CanvasProjects{
		CanvasDocumentService: CanvasDocumentService{
			Store: store,
			OwnerKey: func(ctx context.Context) (string, error) {
				owner, _ := ctx.Value(canvasSyncTestOwnerKey{}).(string)
				return owner, nil
			},
			RequireWritable:     func(*gorm.DB, string) error { return nil },
			ContainsInlineMedia: func(json.RawMessage) bool { return false },
			ActiveAssets: func(*gorm.DB, string, []string) (map[string]string, error) {
				return map[string]string{}, nil
			},
			AssetBytes: func(*gorm.DB, string) (int64, error) { return 0, nil },
			Limits:     func(*gorm.DB) (int64, int64, error) { return 1000, 1 << 30, nil },
			WithQuota:  func(_ string, fn func() error) error { return fn() },
		},
	}
}

func createSyncTestCanvas(t *testing.T, projects CanvasProjects, ctx context.Context, canvasID string) {
	t.Helper()
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "create-" + canvasID,
		Operations: []document.Operation{{
			Type: "create_canvas", ID: canvasID,
			Patch: map[string]json.RawMessage{"title": json.RawMessage(`"同步测试"`)},
		}},
	}); err != nil {
		t.Fatalf("create canvas: %v", err)
	}
}

func TestCanvasOperationsDigestCoversBaseRevisionAndIgnoresEditProofs(t *testing.T) {
	base := canvassvc.CanvasOperationsRequest{
		MutationID: "m1", BaseRevision: 3,
		Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"B"`), BeforeValue: json.RawMessage(`"A"`)}},
	}
	withProof := base
	withProof.EditProofs = []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "s1", Token: "t1"}}
	if canvassvc.CanvasOperationsDigest(base) != canvassvc.CanvasOperationsDigest(withProof) {
		t.Fatal("editProofs must not participate in operation digest")
	}
	refreshed := base
	refreshed.EditProofs = []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "s2", Token: "t2"}}
	if canvassvc.CanvasOperationsDigest(base) != canvassvc.CanvasOperationsDigest(refreshed) {
		t.Fatal("refreshed edit proof must keep business identity")
	}
	changedBase := base
	changedBase.BaseRevision = 4
	if canvassvc.CanvasOperationsDigest(base) == canvassvc.CanvasOperationsDigest(changedBase) {
		t.Fatal("baseRevision must participate in operation digest")
	}
	changedBefore := base
	changedBefore.Operations = []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"B"`), BeforeValue: json.RawMessage(`"X"`)}}
	if canvassvc.CanvasOperationsDigest(base) == canvassvc.CanvasOperationsDigest(changedBefore) {
		t.Fatal("before values must participate in operation digest")
	}
}

func TestApplyCanvasOperationsProofRefreshReplayAndConflictClassification(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-sync-1")
	const canvasID = "canvas-sync-1"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	node, _ := json.Marshal(map[string]any{
		"id": "n1", "type": "text", "title": "节点",
		"metadata": map[string]any{"content": "old", "prompt": "p"},
	})
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-node", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: node}},
	}); err != nil {
		t.Fatal(err)
	}
	lease1, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "sess-a", Action: "acquire"})
	if err != nil || lease1.Token == "" {
		t.Fatalf("acquire lease1: %+v err=%v", lease1, err)
	}
	request := canvassvc.CanvasOperationsRequest{
		MutationID: "mut-content", BaseRevision: 2,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"new"`)},
			Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"old"`)},
		}},
		EditProofs: []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "sess-a", Token: lease1.Token}},
	}
	// 原凭证失效，另一窗口持有租约：未提交请求按租约冲突拒绝且不落回执。
	if _, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "sess-a", Token: lease1.Token, Action: "release"}); err != nil {
		t.Fatal(err)
	}
	leaseB, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "sess-b", Action: "acquire"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, request); err == nil {
		t.Fatal("stale proof must be rejected by lease conflict")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonCanvasEditLeaseConflict {
		t.Fatalf("lease conflict err = %v", err)
	}
	// 其他窗口释放后，原会话重取租约并按同一业务身份重放（不改 mutationId/baseRevision/operations）。
	if _, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "sess-b", Token: leaseB.Token, Action: "release"}); err != nil {
		t.Fatal(err)
	}
	lease2, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "sess-a", Action: "acquire"})
	if err != nil || lease2.Token == lease1.Token {
		t.Fatalf("re-acquire lease2: %+v err=%v", lease2, err)
	}
	refreshed := request
	refreshed.EditProofs = []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "sess-a", Token: lease2.Token}}
	result, err := projects.ApplyCanvasOperations(ctx, canvasID, refreshed)
	if err != nil || result.Replayed || result.Revision != 3 {
		t.Fatalf("refreshed proof replay result=%+v err=%v", result, err)
	}
	// 已提交回执优先于租约/版本校验：换会话、错误凭证、版本已推进仍能读回回执。
	replayReq := request
	replayReq.EditProofs = []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "sess-x", Token: "bad-token"}}
	replay, err := projects.ApplyCanvasOperations(ctx, canvasID, replayReq)
	if err != nil || !replay.Replayed || replay.Revision != 3 {
		t.Fatalf("receipt replay result=%+v err=%v", replay, err)
	}
	// 回执优先于凭证结构/租约校验：空 token 重放同一业务身份仍读回已提交结果。
	emptyProofReplay := request
	emptyProofReplay.EditProofs = []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "sess-x", Token: ""}}
	if replay, err := projects.ApplyCanvasOperations(ctx, canvasID, emptyProofReplay); err != nil || !replay.Replayed || replay.Revision != 3 {
		t.Fatalf("receipt replay must precede credential validation: %+v err=%v", replay, err)
	}
	// 键异参：同 mutationId 改 baseRevision 或操作内容必须返回 canvas_mutation_id_reused。
	reused := refreshed
	reused.BaseRevision = 3
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, reused); err == nil {
		t.Fatal("expected mutation id reuse conflict")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonCanvasMutationIDReused {
		t.Fatalf("reuse err = %v", err)
	}
	// 释放租约后校验叶子路径字段级并发合并与同字段冲突分类：
	// 旧 BaseRevision 修改未冲突字段 title 应直接合并成功并递增 revision，不再一刀切打回。
	mergedTitle, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-rev-merge", BaseRevision: 2,
		Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"新标题"`), BeforeValue: json.RawMessage(`"同步测试"`)}},
	})
	if err != nil || mergedTitle.Revision != 4 {
		t.Fatalf("non-conflicting stale baseRevision should merge cleanly: result=%+v err=%v", mergedTitle, err)
	}
	// 修改同一冲突字段（beforeValue 与服务端现值不一致）必须返回 canvas_field_conflict。
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-field", BaseRevision: 3,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"field-new"`)},
			Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"stale"`)},
		}},
	}); err == nil {
		t.Fatal("expected field conflict")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("field conflict err = %v", err)
	}
	// 同一节点重复证明按协议拒绝。
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-dup-proof", BaseRevision: 4,
		Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"x"`), BeforeValue: json.RawMessage(`"新标题"`)}},
		EditProofs: []canvasmodel.CanvasEditProof{
			{NodeID: "n1", SessionID: "s1", Token: "t1"},
			{NodeID: "n1", SessionID: "s2", Token: "t2"},
		},
	}); err == nil || !strings.Contains(err.Error(), "凭据") {
		t.Fatalf("duplicate node proof err = %v", err)
	}
}

func TestCanvasSyncStatusAgentProjectionAndFailureSeparation(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-agent-status")
	const canvasID = "canvas-agent-status"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	// 未注入 Agent 模块：agent 明确为空（JSON 输出 null）。
	status, err := projects.CanvasSyncStatus(ctx, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if status.Agent != nil {
		t.Fatalf("agent without port = %+v", status.Agent)
	}
	raw, _ := json.Marshal(status)
	if !strings.Contains(string(raw), `"agent":null`) {
		t.Fatalf("sync-status must expose agent:null, got %s", raw)
	}
	// 注入活动端口：投影 runId/status/cleanupPending 控制字段。
	projects.AgentActivity = func(ctx context.Context, ownerKey, canvas string) (canvassvc.CanvasAgentActivityView, bool, error) {
		if ownerKey != "user-agent-status" || canvas != canvasID {
			return canvassvc.CanvasAgentActivityView{}, false, errors.New("wrong scope")
		}
		return canvassvc.CanvasAgentActivityView{RunID: "run-1", Status: "running", CleanupPending: true}, true, nil
	}
	status, err = projects.CanvasSyncStatus(ctx, canvasID)
	if err != nil || status.Agent == nil || status.Agent.RunID != "run-1" || status.Agent.Status != "running" || !status.Agent.CleanupPending {
		t.Fatalf("agent status=%+v err=%v", status.Agent, err)
	}
	// 活动查询故障必须显式返回错误，与空闲分离。
	projects.AgentActivity = func(context.Context, string, string) (canvassvc.CanvasAgentActivityView, bool, error) {
		return canvassvc.CanvasAgentActivityView{}, false, errors.New("agent activity unavailable")
	}
	if _, err := projects.CanvasSyncStatus(ctx, canvasID); err == nil || !strings.Contains(err.Error(), "agent activity unavailable") {
		t.Fatalf("activity query failure must propagate, err=%v", err)
	}
}

func TestCanvasDeletionChecksAgentBusyInsideTransaction(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-agent-delete")
	const canvasID = "canvas-agent-delete"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	busy := true
	failQuery := false
	projects.AgentBusy = func(tx *gorm.DB, ownerKey string, canvasIDs []string) (map[string]canvassvc.CanvasAgentActivityView, error) {
		if failQuery {
			return nil, errors.New("agent busy lookup failed")
		}
		if !busy {
			return nil, nil
		}
		return map[string]canvassvc.CanvasAgentActivityView{
			canvasIDs[0]: {RunID: "run-busy", Status: "running", CleanupPending: false},
		}, nil
	}
	err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID)
	if err == nil {
		t.Fatal("expected canvas_agent_busy")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasAgentBusy || appErr.Status != http.StatusConflict {
		t.Fatalf("agent busy err = %v", err)
	}
	if appErr.Details["canvasId"] != canvasID {
		t.Fatalf("agent busy details = %#v", appErr.Details)
	}
	activity, _ := appErr.Details["agent"].(canvassvc.CanvasAgentActivityView)
	if activity.RunID != "run-busy" || activity.Status != "running" {
		t.Fatalf("agent busy activity = %#v", appErr.Details["agent"])
	}
	_, found, err := storeProject(store, "user-agent-delete", canvasID)
	if err != nil || !found {
		t.Fatalf("busy delete must not delete canvas: found=%v err=%v", found, err)
	}
	failQuery = true
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err == nil || !strings.Contains(err.Error(), "agent busy lookup failed") {
		t.Fatalf("busy lookup failure must block deletion, err=%v", err)
	}
	failQuery = false
	busy = false
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err != nil {
		t.Fatalf("delete after agent idle: %v", err)
	}
	project, found, err := storeProject(store, "user-agent-delete", canvasID)
	if err != nil || found {
		t.Fatalf("expected physically deleted canvas: found=%v project=%+v err=%v", found, project, err)
	}
}

func TestLockCanvasForRunStartSerializesWithCanvasDeletion(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-run-lock")
	const canvasID = "canvas-run-lock"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	locked := make(chan struct{})
	release := make(chan struct{})
	lockDone := make(chan error, 1)
	go func() {
		lockDone <- store.Transaction(func(tx *gorm.DB) error {
			if err := projects.LockCanvasForRunStartTx(tx, "user-run-lock", canvasID); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	deleteDone := make(chan error, 1)
	go func() {
		deleteDone <- projects.DeleteCurrentUserCanvasProject(ctx, canvasID)
	}()
	select {
	case err := <-deleteDone:
		t.Fatalf("deletion must wait for run-start canvas lock, returned early: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	if err := <-lockDone; err != nil {
		t.Fatalf("run start lock transaction: %v", err)
	}
	select {
	case err := <-deleteDone:
		if err != nil {
			t.Fatalf("delete after lock release: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("deletion did not resume after run-start lock release")
	}
	// 已删除画布不能再通过 Agent 启动校验。
	err := store.Transaction(func(tx *gorm.DB) error {
		return projects.LockCanvasForRunStartTx(tx, "user-run-lock", canvasID)
	})
	if err == nil {
		t.Fatal("deleted canvas must reject run start lock")
	}
}

func storeProject(store *gorm.DB, ownerKey, canvasID string) (canvasmodel.CanvasProject, bool, error) {
	var project canvasmodel.CanvasProject
	err := store.Where("owner_key = ? AND id = ?", ownerKey, canvasID).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return canvasmodel.CanvasProject{}, false, nil
	}
	return project, err == nil, err
}

func TestCanvasSyncRejectsLockedNodeWritesAndKeepsRevision(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-locked-1")
	const canvasID = "canvas-locked-1"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	lockedNode, _ := json.Marshal(map[string]any{
		"id": "n1", "type": "image", "title": "锁定图",
		"metadata": map[string]any{"locked": true, "content": "old", "prompt": "p"},
	})
	created, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-create-locked", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: lockedNode}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-locked-edit", BaseRevision: created.Revision,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"new"`)},
			Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"old"`)},
		}},
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("expected canvas_field_conflict for locked node, got %v", err)
	}
	var current canvasmodel.CanvasProject
	if err := store.Where("owner_key = ? AND id = ?", "user-locked-1", canvasID).First(&current).Error; err != nil {
		t.Fatal(err)
	}
	if current.Revision != created.Revision {
		t.Fatalf("revision must not advance on rejected write: got %d want %d (result=%+v)", current.Revision, created.Revision, rejected)
	}
	// 仅修改 metadata.locked 的解锁操作放行，随后普通编辑才可提交。
	unlocked, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-unlock", BaseRevision: created.Revision,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.locked": json.RawMessage(`false`)},
			Before: map[string]json.RawMessage{"metadata.locked": json.RawMessage(`true`)},
		}},
	})
	if err != nil {
		t.Fatalf("unlock failed: %v", err)
	}
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-edit-after-unlock", BaseRevision: unlocked.Revision,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"new"`)},
			Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"old"`)},
		}},
	}); err != nil {
		t.Fatalf("edit after unlock failed: %v", err)
	}
}

// TestApplyCanvasOperationsConcurrentLeafFieldMerge 验证叶子路径字段级并发合并：
// 双并发基于同一 BaseRevision 分别修改不同节点与同一节点的不同叶子字段时全部零冲突合并成功并递增 Revision；
// 仅当修改到同一节点的同一冲突字段时返回 canvas_field_conflict。
func TestApplyCanvasOperationsConcurrentLeafFieldMerge(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "user-leaf-merge"
	const canvasID = "canvas-leaf-merge"
	ctx := canvasSyncTestContext(owner)
	createSyncTestCanvas(t, projects, ctx, canvasID)

	n1, _ := json.Marshal(map[string]any{
		"id": "n1", "type": "text", "title": "节点1",
		"position": map[string]any{"x": 10, "y": 20},
		"metadata": map[string]any{"content": "c1", "prompt": "p1"},
	})
	n2, _ := json.Marshal(map[string]any{
		"id": "n2", "type": "text", "title": "节点2",
		"position": map[string]any{"x": 100, "y": 200},
		"metadata": map[string]any{"content": "c2", "prompt": "p2"},
	})
	seeded, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "seed-two-nodes", BaseRevision: 1,
		Operations: []document.Operation{
			{Type: "create_node", Node: n1},
			{Type: "create_node", Node: n2},
		},
	})
	if err != nil {
		t.Fatalf("seed nodes: %v", err)
	}
	baseRev := seeded.Revision

	// 1) 双并发 goroutine 基于相同 baseRev 修改不同节点（n1 与 n2）：两者全部零冲突成功！
	var wg sync.WaitGroup
	errs := make([]error, 2)
	revs := make([]int64, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
			MutationID: "concurrent-n1", BaseRevision: baseRev,
			Operations: []document.Operation{{
				Type: "patch_node", ID: "n1",
				Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"c1-tabA"`)},
				Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"c1"`)},
			}},
		})
		errs[0], revs[0] = err, res.Revision
	}()
	go func() {
		defer wg.Done()
		res, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
			MutationID: "concurrent-n2", BaseRevision: baseRev,
			Operations: []document.Operation{{
				Type: "patch_node", ID: "n2",
				Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"c2-tabB"`)},
				Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"c2"`)},
			}},
		})
		errs[1], revs[1] = err, res.Revision
	}()
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent distinct-node edit %d failed: %v", i, err)
		}
	}
	if revs[0] == revs[1] {
		t.Fatalf("revisions must strictly increase, got %v", revs)
	}

	// 2) 基于同一过期 baseRev 修改同一节点 n1 的不同叶子字段（position.x 与 metadata.prompt）：零冲突合并成功！
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "same-node-pos", BaseRevision: baseRev,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"position.x": json.RawMessage(`55`)},
			Before: map[string]json.RawMessage{"position.x": json.RawMessage(`10`)},
		}},
	}); err != nil {
		t.Fatalf("patch n1 position.x failed: %v", err)
	}
	merged, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "same-node-prompt", BaseRevision: baseRev,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.prompt": json.RawMessage(`"p1-agent"`)},
			Before: map[string]json.RawMessage{"metadata.prompt": json.RawMessage(`"p1"`)},
		}},
	})
	if err != nil {
		t.Fatalf("patch n1 metadata.prompt with stale baseRev failed: %v", err)
	}
	if merged.Revision != baseRev+4 || !merged.Merged {
		t.Fatalf("revision = %d merged=%v, want rev=%d merged=true", merged.Revision, merged.Merged, baseRev+4)
	}
	var doc map[string]any
	if err := json.Unmarshal(merged.Project, &doc); err != nil {
		t.Fatal(err)
	}
	nodes := doc["nodes"].([]any)
	gotN1 := nodes[0].(map[string]any)
	gotN2 := nodes[1].(map[string]any)
	if gotN1["metadata"].(map[string]any)["content"] != "c1-tabA" ||
		gotN1["metadata"].(map[string]any)["prompt"] != "p1-agent" ||
		gotN1["position"].(map[string]any)["x"] != float64(55) ||
		gotN2["metadata"].(map[string]any)["content"] != "c2-tabB" {
		t.Fatalf("merged document lost concurrent edits: %s", merged.Project)
	}

	// 3) 同一冲突字段（n1.metadata.content 已被改为 c1-tabA，再次以旧值 c1 改 c1-conflict）返回 canvas_field_conflict。
	_, conflictErr := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "same-field-conflict", BaseRevision: baseRev,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"c1-conflict"`)},
			Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"c1"`)},
		}},
	})
	var appErr *kernel.AppError
	if !errors.As(conflictErr, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("same-field conflict must return canvas_field_conflict, got %v", conflictErr)
	}
}

// TestCanvasLoadAndSaveRepairsPurgedMediaReferences 验证强删素材后加载旧画布温和清理断链且继续保存不阻塞。
func TestCanvasLoadAndSaveRepairsPurgedMediaReferences(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "user-purged-media"
	const canvasID = "canvas-purged-media"
	ctx := canvasSyncTestContext(owner)
	now := time.Now().UTC()

	// 先准备真实资源与素材上下文，创建一个媒体节点并保存画布。
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-will-purge", UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "purge/test.png", MimeType: "image/png", Size: 10,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{"asset-will-purge": `{"id":"asset-will-purge","data":{"storageKey":"resource:res-will-purge"}}`}, nil
	}
	createSyncTestCanvas(t, projects, ctx, canvasID)
	mediaNode, _ := json.Marshal(map[string]any{
		"id": "n-img", "type": "image", "title": "图",
		"metadata": map[string]any{
			"assetId": "asset-will-purge", "storageKey": "resource:res-will-purge",
			"content": "/api/resources/res-will-purge/file", "status": "completed",
		},
	})
	created, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "create-media-node", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: mediaNode}},
	})
	if err != nil {
		t.Fatalf("create media node: %v", err)
	}

	// 模拟强删素材：resources 行被软删且素材不再存在。
	if err := store.Model(&storagedto.Resource{}).Where("id = ?", "res-will-purge").Update("status", storagedto.ResourceStatusDeleted).Error; err != nil {
		t.Fatal(err)
	}
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{}, nil
	}

	// 1) 打开旧画布（GET）：，不做内存改写，确保客户端基线与服务端落库快照一致、避免后续操作 409。
	loaded, _, err := projects.CurrentUserCanvasProject(ctx, canvasID)
	if err != nil {
		t.Fatalf("load canvas after media purge failed: %v", err)
	}
	if !strings.Contains(string(loaded), "res-will-purge") {
		t.Fatalf("GET canvas must return persisted payload without in-memory mutation: %s", loaded)
	}

	// 2) 编辑其他字段（例如标题）并保存：保存前自动剥离持久化断链，顺利通过 validateMediaTx 并落库。
	saved, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "rename-after-purge", BaseRevision: created.Revision,
		Operations: []document.Operation{{
			Type: "set_field", Field: "title", Value: json.RawMessage(`"修复后标题"`), BeforeValue: json.RawMessage(`"同步测试"`),
		}},
	})
	if err != nil {
		t.Fatalf("save canvas after media purge should succeed: %v", err)
	}
	if !saved.Repaired {
		t.Fatalf("expected saved.Repaired=true after purging stale media")
	}
	if strings.Contains(string(saved.Project), "res-will-purge") {
		t.Fatalf("saved canvas should have persisted purged reference cleanup: %s", saved.Project)
	}
}

// TestCanvasSaveRebindsDeletedSharedAssetAndClearsOrphanAssetID 验证 H-C1：
// 1) 当原 assetId 被删除但底层 resource 仍属本人 ready 状态且存在同用户另一关联素材时，保存画布自动重绑至新素材不 409；
// 2) 当无任何其他活跃素材行关联该 resource 时，清除陈旧 metadata.assetId 保留有效 resource，当次与后续保存均不 409；
// 3) 本次新引入的无 assetId 媒体节点依然被严格拒绝返回 409 canvas_media_assets_pending。
func TestCanvasSaveRebindsDeletedSharedAssetAndClearsOrphanAssetID(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "user-rebind-shared"
	const canvasID = "canvas-rebind-shared"
	ctx := canvasSyncTestContext(owner)
	now := time.Now().UTC()

	for _, resID := range []string{"res-shared-rebind", "res-orphan-asset"} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: resID, UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "rebind/" + resID + ".png", MimeType: "image/png", Size: 16,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// 初始有两个素材：asset-old-1 与 asset-alt-2 共享 res-shared-rebind；asset-sole 指向 res-orphan-asset。
	activeMap := map[string]string{
		"asset-old-1": `{"id":"asset-old-1","data":{"storageKey":"resource:res-shared-rebind"}}`,
		"asset-alt-2": `{"id":"asset-alt-2","data":{"storageKey":"resource:res-shared-rebind"}}`,
		"asset-sole":  `{"id":"asset-sole","data":{"storageKey":"resource:res-orphan-asset"}}`,
	}
	projects.ActiveAssets = func(_ *gorm.DB, _ string, ids []string) (map[string]string, error) {
		out := make(map[string]string)
		for _, id := range ids {
			if payload, ok := activeMap[id]; ok {
				out[id] = payload
			}
		}
		return out, nil
	}
	// 写入结构化 resource_references，记录 asset-alt-2 关联 res-shared-rebind。
	if err := storagerepository.NewStore(store).ReplaceResourceReferencesTx(
		ctx, store, storagedto.ResourceReferenceOwnerAsset, "asset-alt-2", owner, []string{"res-shared-rebind"}, now,
	); err != nil {
		t.Fatal(err)
	}

	createSyncTestCanvas(t, projects, ctx, canvasID)
	nodeShared, _ := json.Marshal(map[string]any{
		"id": "n-shared", "type": "image", "title": "共享图",
		"metadata": map[string]any{
			"assetId": "asset-old-1", "storageKey": "resource:res-shared-rebind",
			"content": "/api/resources/res-shared-rebind/file",
		},
	})
	nodeOrphan, _ := json.Marshal(map[string]any{
		"id": "n-orphan", "type": "image", "title": "单素材图",
		"metadata": map[string]any{
			"assetId": "asset-sole", "storageKey": "resource:res-orphan-asset",
			"content": "/api/resources/res-orphan-asset/file",
		},
	})
	created, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "create-shared-nodes", BaseRevision: 1,
		Operations: []document.Operation{
			{Type: "create_node", Node: nodeShared},
			{Type: "create_node", Node: nodeOrphan},
		},
	})
	if err != nil {
		t.Fatalf("create nodes: %v", err)
	}

	// 强删 asset-old-1 与 asset-sole，但底层两个 ready resource 依然存在。
	delete(activeMap, "asset-old-1")
	delete(activeMap, "asset-sole")

	// 保存画布其他字段：n-shared 自动重绑至 asset-alt-2，n-orphan 清除陈旧 assetId 保留 resource，绝不 409。
	saved, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "save-after-shared-delete", BaseRevision: created.Revision,
		Operations: []document.Operation{{
			Type: "set_field", Field: "title", Value: json.RawMessage(`"重绑后标题"`), BeforeValue: json.RawMessage(`"同步测试"`),
		}},
	})
	if err != nil {
		t.Fatalf("save after deleting shared asset must succeed without 409, got: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(saved.Project, &doc); err != nil {
		t.Fatal(err)
	}
	nodes := doc["nodes"].([]any)
	sharedMeta := nodes[0].(map[string]any)["metadata"].(map[string]any)
	if sharedMeta["assetId"] != "asset-alt-2" || sharedMeta["storageKey"] != "resource:res-shared-rebind" {
		t.Fatalf("shared node must rebind to asset-alt-2, got %#v", sharedMeta)
	}
	orphanMeta := nodes[1].(map[string]any)["metadata"].(map[string]any)
	if _, hasAssetID := orphanMeta["assetId"]; hasAssetID {
		t.Fatalf("orphan node stale assetId must be cleared, got %#v", orphanMeta)
	}
	if orphanMeta["storageKey"] != "resource:res-orphan-asset" {
		t.Fatalf("orphan node must keep ready resource, got %#v", orphanMeta)
	}

	// 后续再次编辑保存（此时 n-orphan 已无 assetId），仍应顺利保存不 409。
	saved2, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "save-again-after-clear", BaseRevision: saved.Revision,
		Operations: []document.Operation{{
			Type: "set_field", Field: "title", Value: json.RawMessage(`"二次保存"`), BeforeValue: json.RawMessage(`"重绑后标题"`),
		}},
	})
	if err != nil {
		t.Fatalf("subsequent save after assetId clear must succeed, got: %v", err)
	}

	// 安全边界：本次新引入的无 assetId 媒体节点依然被严格拒绝返回 409 canvas_media_assets_pending。
	newUnboundNode, _ := json.Marshal(map[string]any{
		"id": "n-new-unbound", "type": "image", "title": "新未入库图",
		"metadata": map[string]any{"storageKey": "resource:res-orphan-asset"},
	})
	_, err = projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "create-new-unbound", BaseRevision: saved2.Revision,
		Operations: []document.Operation{{Type: "create_node", Node: newUnboundNode}},
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasMediaAssetsPending {
		t.Fatalf("newly introduced media node without assetId must return canvas_media_assets_pending, got %v", err)
	}
}

// TestCanvasMutationReceiptLightweightAndExpiredCleanup 验证 H-C2：
// 1) canvas_mutation_receipts.result_json 仅存轻量 Summary，绝不含整份画布文档正文；
// 2) DecodeCanvasOperationsReceipt 严格仅解码权威 summary 信封并拒绝旧裸回执格式；
// 3) CleanupExpiredCanvasMutationReceipts 准确删除超过 7 天的过期回执并保留 7 天内新回执。
func TestCanvasMutationReceiptLightweightAndExpiredCleanup(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "user-receipt-lite"
	const canvasID = "canvas-receipt-lite"
	ctx := canvasSyncTestContext(owner)

	createSyncTestCanvas(t, projects, ctx, canvasID)
	bigText := strings.Repeat("LARGE_CANVAS_PAYLOAD_BODY_", 200)
	nodeRaw, _ := json.Marshal(map[string]any{
		"id": "n-big", "type": "text", "title": "大节点",
		"metadata": map[string]any{"content": bigText},
	})
	res, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "mut-lite-1", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: nodeRaw}},
	})
	if err != nil {
		t.Fatalf("apply ops: %v", err)
	}

	var receipt canvasmodel.CanvasMutationReceipt
	if err := store.Where("owner_key = ? AND canvas_id = ? AND mutation_id = ?", owner, canvasID, "mut-lite-1").First(&receipt).Error; err != nil {
		t.Fatalf("query receipt: %v", err)
	}
	if strings.Contains(receipt.ResultJSON, "LARGE_CANVAS_PAYLOAD_BODY_") || strings.Contains(receipt.ResultJSON, `"nodes"`) {
		t.Fatalf("receipt result_json must NOT store full canvas document: len=%d body=%s", len(receipt.ResultJSON), receipt.ResultJSON)
	}
	if !strings.Contains(receipt.ResultJSON, `"summary"`) {
		t.Fatalf("receipt result_json must store lightweight summary envelope: %s", receipt.ResultJSON)
	}

	// 严格信封解码：合法 summary 信封正确还原，裸旧格式回执必须被拒绝。
	var decoded canvassvc.CanvasOperationsResult
	if err := canvassvc.DecodeCanvasOperationsReceipt(receipt.ResultJSON, &decoded); err != nil {
		t.Fatalf("envelope decode failed: %v", err)
	}
	if decoded.Revision != res.Revision || decoded.MutationID != "mut-lite-1" || len(decoded.Project) != 0 {
		t.Fatalf("unexpected envelope decode result: %+v", decoded)
	}
	var legacyDecoded canvassvc.CanvasOperationsResult
	if err := canvassvc.DecodeCanvasOperationsReceipt(`{"revision":9,"mutationId":"legacy-m","project":{"id":"c1"}}`, &legacyDecoded); err == nil {
		t.Fatalf("legacy bare receipt must be rejected, got: %+v", legacyDecoded)
	}

	// 写入一条 8 天前的过期回执，清理 worker 应精准删除过期回执、保留当次新回执。
	expired := canvasmodel.CanvasMutationReceipt{
		ID: "rcpt-expired-1", OwnerKey: owner, CanvasID: canvasID, MutationID: "mut-expired-8d",
		PayloadDigest: "digest-expired", ResultJSON: `{"summary":{"id":"canvas-receipt-lite","revision":1}}`,
		Revision: 1, CreatedAt: time.Now().UTC().Add(-8 * 24 * time.Hour),
	}
	if err := store.Create(&expired).Error; err != nil {
		t.Fatalf("seed expired receipt: %v", err)
	}
	deleted, err := CleanupExpiredCanvasMutationReceipts(ctx, store, CanvasMutationReceiptRetention)
	if err != nil {
		t.Fatalf("cleanup expired receipts: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted expired receipts = %d, want 1", deleted)
	}
	var remaining []canvasmodel.CanvasMutationReceipt
	if err := store.Where("owner_key = ? AND canvas_id = ?", owner, canvasID).Find(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range remaining {
		if row.MutationID == "mut-expired-8d" {
			t.Fatalf("expired receipt should be deleted")
		}
	}
	if res.Revision != 2 {
		t.Fatalf("revision = %d, want 2", res.Revision)
	}
}

// TestApplyCanvasOperationsCreateCanvasValidatesConnectionStyle 验证 create_canvas 顶层字段白名单
// 与 connectionStyle 严格枚举校验一致：合法值保留、null 忽略、非法值返回 400 invalid_argument。
func TestApplyCanvasOperationsCreateCanvasValidatesConnectionStyle(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-create-conn-style")

	// 1. 合法 connectionStyle="step" 正常建布并落库保留（常规快路径不返回 Project，改为查库校验）。
	res, err := projects.ApplyCanvasOperations(ctx, "canvas-style-ok", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-create-style-ok",
		Operations: []document.Operation{{
			Type: "create_canvas",
			ID:   "canvas-style-ok",
			Patch: map[string]json.RawMessage{
				"title":           json.RawMessage(`"折线画布"`),
				"connectionStyle": json.RawMessage(`"step"`),
			},
		}},
	})
	if err != nil {
		t.Fatalf("create_canvas with valid connectionStyle failed: %v", err)
	}
	if len(res.Project) != 0 || res.CreatedAt == "" || res.UpdatedAt == "" {
		t.Fatalf("fast path create_canvas must omit Project and return timestamps: %+v", res)
	}
	loadedOK, _, err := projects.CurrentUserCanvasProject(ctx, "canvas-style-ok")
	if err != nil {
		t.Fatalf("load canvas-style-ok: %v", err)
	}
	var okDoc map[string]any
	if err := json.Unmarshal(loadedOK, &okDoc); err != nil {
		t.Fatal(err)
	}
	if okDoc["connectionStyle"] != "step" {
		t.Fatalf("created canvas connectionStyle = %#v, want \"step\"", okDoc["connectionStyle"])
	}

	// 2. connectionStyle=null 正常建布且不写入冗余 null 键。
	resNull, err := projects.ApplyCanvasOperations(ctx, "canvas-style-null", canvassvc.CanvasOperationsRequest{
		MutationID: "mut-create-style-null",
		Operations: []document.Operation{{
			Type: "create_canvas",
			ID:   "canvas-style-null",
			Patch: map[string]json.RawMessage{
				"title":           json.RawMessage(`"默认画布"`),
				"connectionStyle": json.RawMessage(`null`),
			},
		}},
	})
	if err != nil {
		t.Fatalf("create_canvas with null connectionStyle failed: %v", err)
	}
	if len(resNull.Project) != 0 {
		t.Fatalf("fast path create_canvas must omit Project: %s", resNull.Project)
	}
	loadedNull, _, err := projects.CurrentUserCanvasProject(ctx, "canvas-style-null")
	if err != nil {
		t.Fatalf("load canvas-style-null: %v", err)
	}
	var nullDoc map[string]any
	if err := json.Unmarshal(loadedNull, &nullDoc); err != nil {
		t.Fatal(err)
	}
	if _, exists := nullDoc["connectionStyle"]; exists {
		t.Fatalf("null connectionStyle should not be persisted: %#v", nullDoc["connectionStyle"])
	}

	// 3. 非法值全部返回 400 invalid_argument。
	var appErr *kernel.AppError
	for i, raw := range []string{`""`, `"curved"`, `123`, `{}`} {
		_, err := projects.ApplyCanvasOperations(ctx, "canvas-style-bad", canvassvc.CanvasOperationsRequest{
			MutationID: "mut-create-style-bad-" + string(rune('a'+i)),
			Operations: []document.Operation{{
				Type: "create_canvas",
				ID:   "canvas-style-bad",
				Patch: map[string]json.RawMessage{
					"title":           json.RawMessage(`"非法画布"`),
					"connectionStyle": json.RawMessage(raw),
				},
			}},
		})
		if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonInvalidArgument {
			t.Fatalf("create_canvas invalid connectionStyle %s: want 400 invalid_argument, got %v", raw, err)
		}
	}
}
