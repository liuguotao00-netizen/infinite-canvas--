package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
)

func seedHardDeleteResourceVersion(t *testing.T, projects CanvasProjects, ownerKey, canvasID, versionID, nodeID string, media, candidates, generation, inputSnapshot, receipt string) {
	t.Helper()
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	seedRawCanvasVersion(t, projects, ownerKey, canvasID, canvasmodel.CanvasMediaVersion{
		ID: versionID, NodeID: nodeID, VersionNumber: 1, Source: canvassvc.CanvasMediaVersionSourceGenerate,
		MediaJSON: media, CandidatesJSON: candidates, GenerationJSON: generation,
		InputSnapshotJSON: inputSnapshot, ReceiptJSON: receipt, CreatedAt: now,
	})
	if err := projects.Store.Create(&canvasmodel.CanvasMediaVersionCounter{
		OwnerKey: ownerKey, CanvasID: canvasID, NodeID: nodeID, LastNumber: 1,
	}).Error; err != nil {
		t.Fatalf("seed version counter: %v", err)
	}
}

// TestCanvasHardDeleteImmediatelyRemovesRowsAndReleasesResources 验证删除画布立即物理硬删
// 画布行、媒体版本、版本号计数器、变更回执、分享与资源引用，并同事务触发无引用资源释放与提交后配额刷新。
func TestCanvasHardDeleteImmediatelyRemovesRowsAndReleasesResources(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const ownerKey = "user-hard-delete-1"
	const canvasID = "canvas-hard-delete-1"
	ctx := canvasSyncTestContext(ownerKey)
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)

	var releasedIDs []string
	releaseCalls := 0
	afterCalls := 0
	projects.ReleaseStorageResources = func(_ *gorm.DB, _ string, resourceIDs []string) (storagesvc.ResourceReleaseResult, error) {
		releaseCalls++
		releasedIDs = append([]string(nil), resourceIDs...)
		return storagesvc.ResourceReleaseResult{Deleted: resourceIDs}, nil
	}
	projects.AfterStorageResourcesReleased = func(string) { afterCalls++ }

	seedHardDeleteResourceVersion(t, projects, ownerKey, canvasID, "ver-hd", "n1",
		`{"storageKey":"resource:res-media"}`,
		`[{"outputIndex":0,"media":{"storageKey":"resource:res-cand"}}]`,
		`{"references":["resource:res-gen"]}`,
		`{"url":"/api/resources/res-input/file"}`,
		`{"resourceId":"res-receipt"}`)
	now := time.Now().UTC()
	for _, id := range []string{"res-doc", "res-bare"} {
		if err := store.Create(&storagedto.Resource{
			ID: id, UserID: ownerKey, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", MimeType: "image/png", Size: 4, ObjectKey: "hard-delete/" + id + ".png",
			CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatalf("seed resource %s: %v", id, err)
		}
	}
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "attach-doc-resources", BaseRevision: 2,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch: map[string]json.RawMessage{
				"metadata.legacy": json.RawMessage(`{"resourceId":"res-bare","note":"resource:res-doc"}`),
			},
			Before: map[string]json.RawMessage{
				"metadata.legacy": json.RawMessage(`null`),
			},
		}},
	}); err != nil {
		t.Fatalf("attach doc resources: %v", err)
	}

	// 删除画布立即物理硬删并即时释放全部文档与版本关联资源。
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err != nil {
		t.Fatalf("hard delete canvas: %v", err)
	}
	wantIDs := []string{"res-bare", "res-cand", "res-doc", "res-gen", "res-input", "res-media", "res-receipt"}
	if releaseCalls != 1 || fmt.Sprint(releasedIDs) != fmt.Sprint(wantIDs) {
		t.Fatalf("released ids mismatch: calls=%d ids=%v want=%v", releaseCalls, releasedIDs, wantIDs)
	}
	if afterCalls != 1 {
		t.Fatalf("after-commit hook calls=%d want 1", afterCalls)
	}
	repo := canvasrepo.NewStore(store)
	if _, found, err := repo.FindUserCanvasProject(ownerKey, canvasID); err != nil || found {
		t.Fatalf("canvas row must be physically deleted: found=%v err=%v", found, err)
	}
	if _, found, err := repo.GetCanvasMediaVersion(ownerKey, canvasID, "ver-hd"); err != nil || found {
		t.Fatalf("canvas versions must be physically deleted: found=%v err=%v", found, err)
	}
	var counterCount int64
	if err := store.Model(&canvasmodel.CanvasMediaVersionCounter{}).Where("owner_key = ? AND canvas_id = ?", ownerKey, canvasID).Count(&counterCount).Error; err != nil || counterCount != 0 {
		t.Fatalf("canvas counters must be physically deleted: count=%d err=%v", counterCount, err)
	}
	var receiptCount int64
	if err := store.Model(&canvasmodel.CanvasMutationReceipt{}).Where("owner_key = ? AND canvas_id = ?", ownerKey, canvasID).Count(&receiptCount).Error; err != nil || receiptCount != 0 {
		t.Fatalf("canvas mutation receipts must be physically deleted: count=%d err=%v", receiptCount, err)
	}
	// 重复删除幂等：不报错、不重复触发存储释放。
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err != nil {
		t.Fatalf("repeat hard delete must be idempotent: %v", err)
	}
	if releaseCalls != 1 || afterCalls != 1 {
		t.Fatalf("repeat delete must not re-release resources: releaseCalls=%d afterCalls=%d", releaseCalls, afterCalls)
	}
}

// TestCanvasHardDeleteReleaseFailureRollsBackAtomically 验证资源释放失败时整个硬删事务完整回滚。
func TestCanvasHardDeleteReleaseFailureRollsBackAtomically(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const ownerKey = "user-hard-delete-rollback"
	const canvasID = "canvas-hard-delete-rollback"
	ctx := canvasSyncTestContext(ownerKey)
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	seedHardDeleteResourceVersion(t, projects, ownerKey, canvasID, "ver-rb", "n1",
		`{"storageKey":"resource:res-rb"}`, "", "", "", "")

	afterCalls := 0
	projects.AfterStorageResourcesReleased = func(string) { afterCalls++ }
	projects.ReleaseStorageResources = func(_ *gorm.DB, _ string, _ []string) (storagesvc.ResourceReleaseResult, error) {
		return storagesvc.ResourceReleaseResult{}, errors.New("storage reference lookup failed")
	}
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err == nil {
		t.Fatal("expected delete failure when storage release fails")
	}
	if afterCalls != 0 {
		t.Fatalf("failed delete must not call after-release hook: %d", afterCalls)
	}
	repo := canvasrepo.NewStore(store)
	if _, found, err := repo.FindUserCanvasProject(ownerKey, canvasID); err != nil || !found {
		t.Fatalf("failed delete must rollback canvas row: found=%v err=%v", found, err)
	}
	if _, found, err := repo.GetCanvasMediaVersion(ownerKey, canvasID, "ver-rb"); err != nil || !found {
		t.Fatalf("failed delete must rollback media versions: found=%v err=%v", found, err)
	}
}
