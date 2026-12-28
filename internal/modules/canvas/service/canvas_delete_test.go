package service

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
)

func TestDeleteCanvasProjectsTransactionalAndRetryable(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const owner, projectID = "owner-del", "project-del"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	project := canvasmodel.CanvasProject{
		OwnerKey: owner, ID: projectID, Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"id":"` + projectID + `","title":"删除测试","nodes":[{"id":"n1","type":"image","metadata":{"storageKey":"resource:res-del-1"}}],"connections":[]}`,
	}
	if _, err := canvasrepository.NewStore(store).SaveUserCanvasProject(project); err != nil {
		t.Fatal(err)
	}
	repo := canvasrepository.NewStore(store)
	if _, err := repo.ChangeCanvasEditLease(owner, projectID, canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1"}, "acquire", "t1", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateCanvasShare(store, owner, projectID, CanvasShareRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := RecordCanvasSnapshotInTx(context.Background(), tx, project, CanvasSnapshotReasonAuto, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// 有活跃租约时删除事务失败且不产生部分删除（含历史快照完好保留）。
	if _, err := DeleteCanvasProjectsClearingLeases(store, owner, []string{projectID}, nil, nil); err == nil {
		t.Fatal("delete with active edit lease must be rejected")
	}
	var snapCount int64
	if err := store.Model(&canvasmodel.CanvasSnapshot{}).Where("owner_key = ? AND canvas_id = ?", owner, projectID).Count(&snapCount).Error; err != nil || snapCount != 1 {
		t.Fatalf("failed delete must preserve snapshots before guards pass: count=%d err=%v", snapCount, err)
	}
	_, found, err := repo.FindUserCanvasProject(owner, projectID)
	if err != nil || !found {
		t.Fatalf("failed delete must not partially delete project: found=%v err=%v", found, err)
	}
	if _, err := repo.CanvasShareForProject(owner, projectID); err != nil {
		t.Fatalf("failed delete must not remove share: %v", err)
	}
	// 释放租约后若资源释放回调失败，整体事务原子回滚（画布、分享保留）。
	if _, err := repo.ChangeCanvasEditLease(owner, projectID, canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1"}, "release", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteCanvasProjectsClearingLeases(store, owner, []string{projectID}, nil, func(_ *gorm.DB, _ string, _ []string) (storagesvc.ResourceReleaseResult, error) {
		return storagesvc.ResourceReleaseResult{}, errors.New("storage release unavailable")
	}); err == nil {
		t.Fatal("release error must roll back hard delete")
	}
	if _, found, err := repo.FindUserCanvasProject(owner, projectID); err != nil || !found {
		t.Fatalf("rollback must preserve project row: found=%v err=%v", found, err)
	}
	// 删除成功：项目行、租约、分享同事务物理硬删，并释放候选资源。
	var releasedIDs []string
	released, err := DeleteCanvasProjectsClearingLeases(store, owner, []string{projectID}, nil, func(_ *gorm.DB, _ string, resourceIDs []string) (storagesvc.ResourceReleaseResult, error) {
		releasedIDs = append([]string(nil), resourceIDs...)
		return storagesvc.ResourceReleaseResult{Deleted: resourceIDs}, nil
	})
	if err != nil || !released {
		t.Fatalf("hard delete project: released=%v err=%v", released, err)
	}
	if len(releasedIDs) != 1 || releasedIDs[0] != "res-del-1" {
		t.Fatalf("released ids = %v, want [res-del-1]", releasedIDs)
	}
	if _, found, err := repo.FindUserCanvasProject(owner, projectID); err != nil || found {
		t.Fatalf("hard delete must remove project row: found=%v err=%v", found, err)
	}
	if _, err := repo.CanvasShareForProject(owner, projectID); !canvasrepository.IsCanvasShareNotFound(err) {
		t.Fatalf("share should be deleted with project: %v", err)
	}
	leases, err := repo.ListCanvasEditLeases(owner, projectID, time.Now().UTC())
	if err != nil || len(leases) != 0 {
		t.Fatalf("leases should be cleared: %+v err=%v", leases, err)
	}
	// 重试删除幂等成功。
	if releasedAgain, err := DeleteCanvasProjectsClearingLeases(store, owner, []string{projectID}, nil, nil); err != nil || releasedAgain {
		t.Fatalf("retry delete should be idempotent: released=%v err=%v", releasedAgain, err)
	}
}
