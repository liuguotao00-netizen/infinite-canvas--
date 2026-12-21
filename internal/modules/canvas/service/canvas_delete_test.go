package service

import (
	"testing"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/database"
)

func TestDeleteCanvasProjectsTransactionalAndRetryable(t *testing.T) {
	store := database.OpenTestDB(t)
	const owner, projectID = "owner-del", "project-del"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	project := canvasmodel.CanvasProject{
		OwnerKey: owner, ID: projectID, Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"id":"` + projectID + `","title":"删除测试","nodes":[],"connections":[]}`,
	}
	if err := store.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	repo := canvasrepository.NewStore(store)
	if _, err := repo.ChangeCanvasEditLease(owner, projectID, canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1"}, "acquire", "t1", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateCanvasShare(store, owner, projectID, CanvasShareRequest{}); err != nil {
		t.Fatal(err)
	}
	// 有活跃租约时删除事务失败且不产生部分删除。
	if err := DeleteCanvasProjectsClearingLeases(store, owner, []string{projectID}, now); err == nil {
		t.Fatal("delete with active edit lease must be rejected")
	}
	loaded, found, err := repo.FindUserCanvasProject(owner, projectID)
	if err != nil || !found || loaded.DeletedAt != "" {
		t.Fatalf("failed delete must not partially delete project: found=%v err=%v", found, err)
	}
	if _, err := repo.CanvasShareForProject(owner, projectID); err != nil {
		t.Fatalf("failed delete must not remove share: %v", err)
	}
	// 释放租约后删除成功：项目软删、租约与分享同事务清理。
	if _, err := repo.ChangeCanvasEditLease(owner, projectID, canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1"}, "release", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := DeleteCanvasProjectsClearingLeases(store, owner, []string{projectID}, now); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	loaded, found, err = repo.FindUserCanvasProject(owner, projectID)
	if err != nil || !found || loaded.DeletedAt == "" {
		t.Fatalf("soft delete not persisted: loaded=%+v found=%v err=%v", loaded, found, err)
	}
	if _, err := repo.CanvasShareForProject(owner, projectID); !canvasrepository.IsCanvasShareNotFound(err) {
		t.Fatalf("share should be deleted with project: %v", err)
	}
	leases, err := repo.ListCanvasEditLeases(owner, projectID, time.Now().UTC())
	if err != nil || len(leases) != 0 {
		t.Fatalf("leases should be cleared: %+v err=%v", leases, err)
	}
	// 重试删除幂等成功。
	if err := DeleteCanvasProjectsClearingLeases(store, owner, []string{projectID}, now); err != nil {
		t.Fatalf("retry delete should be idempotent: %v", err)
	}
}
