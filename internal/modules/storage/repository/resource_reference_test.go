package repository

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
)

func TestResourceReferencesReplaceListAndDelete(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	ctx := context.Background()
	now := time.Now().UTC()

	// 1. 替换写入（含重复与空白 resourceID 自动去重）。
	if err := store.ReplaceResourceReferencesTx(ctx, db, storagedto.ResourceReferenceOwnerAPICallLog, "log-1", "u-1", []string{"res-1", "res-2", "res-1", "  "}, now); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceResourceReferencesTx(ctx, db, storagedto.ResourceReferenceOwnerAPICallLog, "log-2", "u-2", []string{"res-1"}, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	// 2. 按资源 ID + 用户查询精准命中。
	refs, err := store.ListResourceReferencesByResources(ctx, "u-1", storagedto.ResourceReferenceOwnerAPICallLog, []string{"res-1", "res-2"}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 {
		t.Fatalf("expected 2 refs for u-1, got %+v", refs)
	}

	// 不限用户查询 res-1 命中两个引用方。
	allRes1, err := store.ListResourceReferencesByResources(ctx, "", "", []string{"res-1"}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(allRes1) != 2 {
		t.Fatalf("expected 2 refs for res-1 across users, got %+v", allRes1)
	}

	// 3. 覆盖替换：移除 res-2，只保留 res-3。
	if err := store.ReplaceResourceReferencesTx(ctx, db, storagedto.ResourceReferenceOwnerAPICallLog, "log-1", "u-1", []string{"res-3"}, now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	res2Refs, err := store.ListResourceReferencesByResources(ctx, "u-1", storagedto.ResourceReferenceOwnerAPICallLog, []string{"res-2"}, 50)
	if err != nil || len(res2Refs) != 0 {
		t.Fatalf("replaced ref res-2 should be gone: %+v err=%v", res2Refs, err)
	}
	res3Refs, err := store.ListResourceReferencesByResources(ctx, "u-1", storagedto.ResourceReferenceOwnerAPICallLog, []string{"res-3"}, 50)
	if err != nil || len(res3Refs) != 1 || res3Refs[0].OwnerID != "log-1" {
		t.Fatalf("expected res-3 ref for log-1, got %+v err=%v", res3Refs, err)
	}

	// 4. 按单个与批量 owner 删除。
	if err := store.DeleteResourceReferencesByOwnerTx(ctx, db, storagedto.ResourceReferenceOwnerAPICallLog, "log-1"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteResourceReferencesByOwnersTx(ctx, db, storagedto.ResourceReferenceOwnerAPICallLog, []string{"log-2"}); err != nil {
		t.Fatal(err)
	}
	remaining, err := store.ListResourceReferencesByResources(ctx, "", "", []string{"res-1", "res-3"}, 50)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected all deleted refs gone, got %+v err=%v", remaining, err)
	}
}
