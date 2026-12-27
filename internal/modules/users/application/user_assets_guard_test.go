package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

func newAssetGuardTestService(t *testing.T, store *gorm.DB, guard func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error)) Service {
	t.Helper()
	return New(store, Deps{
		Storage:                storageMod.NewRuntime(),
		RequireStorageWritable: func(string) error { return nil },
		RuntimePolicy: func(*gorm.DB) (settingssvc.RuntimeResourcePolicy, error) {
			return settingssvc.RuntimeResourcePolicy{AssetCount: 1000, StructuredDataMB: 100, RecycleBinRetentionDays: 1}, nil
		},
		CanvasBytes: func(tx *gorm.DB, userID string) (int64, error) { return 0, nil },
		AssetMutationLock: func(tx *gorm.DB, userID string) error {
			return nil
		},
		AssetUseGuard: guard,
	})
}

func assetJSON(id, title, status, storageKey, updatedAt string, tags ...string) json.RawMessage {
	data := map[string]any{"storageKey": storageKey, "width": 100, "height": 100, "bytes": 10, "mimeType": "image/png"}
	payload := map[string]any{
		"id": id, "kind": "image", "title": title, "status": status, "data": data, "tags": tags,
	}
	if updatedAt != "" {
		payload["updatedAt"] = updatedAt
	}
	raw, _ := json.Marshal(payload)
	return raw
}

func TestUpsertAssetAllowsPlainTitleAndTagUpdateWithoutReferenceGuard(t *testing.T) {
	store := testdb.OpenTestDB(t)
	guardCalls := 0
	svc := newAssetGuardTestService(t, store, func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
		guardCalls++
		return []AssetUseConflict{{AssetID: checks[0].AssetID, CanvasIDs: []string{"c1"}, Scopes: []string{"primary"}}}, nil
	})
	actor := usersdto.AuthUser{ID: "asset-owner-1", Username: "owner"}
	created, err := svc.UpsertCurrentAssetJSON(actor, "", assetJSON("a1", "旧标题", "confirmed", "resource:res-1", "", "旧标签"))
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" {
		t.Fatal("expected asset id")
	}
	// 纯标题/标签/分类变更：不调用反向引用守卫，即使素材被画布引用也允许。
	updated, err := svc.UpsertCurrentAssetJSON(actor, created.ID, assetJSON(created.ID, "新标题", "confirmed", "resource:res-1", "", "新标签"))
	if err != nil {
		t.Fatalf("plain title/tag update must pass: %v", err)
	}
	if updated.Title != "新标题" || guardCalls != 0 {
		t.Fatalf("title=%q guardCalls=%d", updated.Title, guardCalls)
	}
}

func TestUpsertAssetReplacementAndArchiveUseAssetInUseGuard(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var lastChecks []AssetUseCheck
	conflict := false
	svc := newAssetGuardTestService(t, store, func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
		lastChecks = checks
		if conflict {
			return []AssetUseConflict{{AssetID: checks[0].AssetID, CanvasIDs: []string{"canvas-1"}, NodeIDs: []string{"node-1"}, Scopes: []string{"primary"}}}, nil
		}
		return nil, nil
	})
	actor := usersdto.AuthUser{ID: "asset-owner-2", Username: "owner"}
	created, err := svc.UpsertCurrentAssetJSON(actor, "", assetJSON("a1", "素材", "confirmed", "resource:res-old", ""))
	if err != nil {
		t.Fatal(err)
	}
	// 替换主资源且被画布主媒体引用：返回稳定 asset_in_use 并整体回滚。
	conflict = true
	_, err = svc.UpsertCurrentAssetJSON(actor, created.ID, assetJSON(created.ID, "素材", "confirmed", "resource:res-new", ""))
	if err == nil {
		t.Fatal("expected asset_in_use on replacement")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse || appErr.Status != 409 {
		t.Fatalf("err = %v", err)
	}
	if len(lastChecks) != 1 || lastChecks[0].CheckHistory || len(lastChecks[0].ResourceIDs) != 2 {
		t.Fatalf("replacement check = %+v", lastChecks)
	}
	rows, err := usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{created.ID})
	if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Payload, "resource:res-old") {
		t.Fatalf("replacement must roll back asset row: %+v err=%v", rows, err)
	}
	// 归档：历史与预览引用一起校验（CheckHistory=true），命中时拒绝。
	conflict = true
	_, err = svc.UpsertCurrentAssetJSON(actor, created.ID, assetJSON(created.ID, "素材", "archived", "resource:res-old", ""))
	if err == nil {
		t.Fatal("expected asset_in_use on archive")
	}
	if len(lastChecks) != 1 || !lastChecks[0].CheckHistory {
		t.Fatalf("archive check = %+v", lastChecks)
	}
	rows, _ = usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{created.ID})
	if len(rows) != 1 || rows[0].Status != "confirmed" {
		t.Fatalf("archive must roll back status: %+v", rows)
	}
	// 无引用时归档成功。
	conflict = false
	if _, err := svc.UpsertCurrentAssetJSON(actor, created.ID, assetJSON(created.ID, "素材", "archived", "resource:res-old", "")); err != nil {
		t.Fatalf("archive without references should pass: %v", err)
	}
}

func TestDeleteCurrentAssetsBatchRollsBackWhenAnyAssetReferenced(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var guardChecks []AssetUseCheck
	guardCalls := 0
	conflictID := "a1"
	var guardErr error
	svc := newAssetGuardTestService(t, store, func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
		guardCalls++
		guardChecks = checks
		if guardErr != nil {
			return nil, guardErr
		}
		for _, check := range checks {
			if check.AssetID == conflictID {
				return []AssetUseConflict{{AssetID: check.AssetID, CanvasIDs: []string{"c1"}, Scopes: []string{"history"}}}, nil
			}
		}
		return nil, nil
	})
	actor := usersdto.AuthUser{ID: "asset-owner-3", Username: "owner"}
	for _, id := range []string{"a1", "a2"} {
		if _, err := svc.UpsertCurrentAssetJSON(actor, "", assetJSON(id, id, "confirmed", "resource:res-"+id, "")); err != nil {
			t.Fatal(err)
		}
	}
	err := svc.DeleteCurrentAssets(actor, []string{"a1", "a2"}, false)
	if err == nil {
		t.Fatal("expected batch delete asset_in_use")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse {
		t.Fatalf("err = %v", err)
	}
	if guardCalls != 1 || len(guardChecks) != 2 || !guardChecks[0].CheckHistory || !guardChecks[1].CheckHistory {
		t.Fatalf("guard calls=%d checks=%+v", guardCalls, guardChecks)
	}
	rows, _ := usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{"a1", "a2"})
	if len(rows) != 2 {
		t.Fatalf("batch delete must roll back all rows, remaining=%d", len(rows))
	}
	// 守卫查询失败必须阻止删除而不是静默放行。
	guardErr = errors.New("reference lookup failed")
	if err := svc.DeleteCurrentAssets(actor, []string{"a1"}, false); err == nil || !strings.Contains(err.Error(), "reference lookup failed") {
		t.Fatalf("guard error = %v", err)
	}
	rows, _ = usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{"a1"})
	if len(rows) != 1 {
		t.Fatal("failed guard must keep asset")
	}
	// 无冲突时批量删除成功。
	guardErr = nil
	conflictID = ""
	if err := svc.DeleteCurrentAssets(actor, []string{"a1", "a2"}, false); err != nil {
		t.Fatalf("delete unreferenced assets: %v", err)
	}
	rows, _ = usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{"a1", "a2"})
	if len(rows) != 0 {
		t.Fatalf("assets should be deleted, remaining=%d", len(rows))
	}
}

func TestUpsertTextAssetContentReplacementUsesGuard(t *testing.T) {
	store := testdb.OpenTestDB(t)
	guardCalls := 0
	svc := newAssetGuardTestService(t, store, func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
		guardCalls++
		return []AssetUseConflict{{AssetID: checks[0].AssetID, CanvasIDs: []string{"c1"}, Scopes: []string{"primary"}}}, nil
	})
	actor := usersdto.AuthUser{ID: "asset-owner-text", Username: "owner"}
	raw := func(title, content string) json.RawMessage {
		encoded, _ := json.Marshal(map[string]any{
			"id": "text-a1", "kind": "text", "title": title, "status": "confirmed", "data": map[string]any{"content": content},
		})
		return encoded
	}
	if _, err := svc.UpsertCurrentAssetJSON(actor, "", raw("文本", "旧内容")); err != nil {
		t.Fatal(err)
	}
	// 纯标题/标签更新：不触发守卫。
	if _, err := svc.UpsertCurrentAssetJSON(actor, "text-a1", raw("新标题", "旧内容")); err != nil || guardCalls != 0 {
		t.Fatalf("text title update err=%v guardCalls=%d", err, guardCalls)
	}
	// 文本主内容替换：触发守卫，被画布引用时拒绝。
	_, err := svc.UpsertCurrentAssetJSON(actor, "text-a1", raw("新标题", "新内容"))
	if err == nil {
		t.Fatal("text content replacement must be guarded")
	}
	if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonAssetInUse || guardCalls != 1 {
		t.Fatalf("err=%v guardCalls=%d", err, guardCalls)
	}
}

func TestCleanupExpiredArchivedAssetsAdvancesPastReferencedQueue(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := newAssetGuardTestService(t, store, func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
		conflicts := make([]AssetUseConflict, 0)
		for _, check := range checks {
			// 前 100 条持续被画布引用，只有更晚过期且未被引用的条目可清理。
			if check.AssetID != "a-100" && check.AssetID != "a-101" {
				conflicts = append(conflicts, AssetUseConflict{AssetID: check.AssetID, CanvasIDs: []string{"c1"}, Scopes: []string{"primary"}})
			}
		}
		return conflicts, nil
	})
	actor := usersdto.AuthUser{ID: "asset-owner-queue", Username: "owner"}
	base := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 101; i++ {
		id := fmt.Sprintf("a-%03d", i)
		row := usersmodel.Asset{
			ID: id, UserID: actor.ID, Kind: "image", Title: id, Status: usersdto.AssetStatusArchived,
			Payload:   string(assetJSON(id, id, usersdto.AssetStatusArchived, "resource:res-"+id, "")),
			UpdatedAt: base.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		}
		if err := store.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.CleanupExpiredArchivedAssets(store); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	rows, err := usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{"a-000", "a-099", "a-100"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("referenced queue must be retained and 101st cleaned, remaining=%d", len(rows))
	}
	for _, row := range rows {
		if row.ID == "a-100" {
			t.Fatal("unreferenced 101st archived asset must be cleaned")
		}
	}
	// 再次追加一条更晚过期的未引用素材：前 100 条仍被引用，游标必须再次越过它们并推进清理。
	next := usersmodel.Asset{
		ID: "a-101", UserID: actor.ID, Kind: "image", Title: "a-101", Status: usersdto.AssetStatusArchived,
		Payload:   string(assetJSON("a-101", "a-101", usersdto.AssetStatusArchived, "resource:res-a-101", "")),
		UpdatedAt: base.Add(101 * 24 * time.Hour).Format(time.RFC3339),
	}
	if err := store.Create(&next).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.CleanupExpiredArchivedAssets(store); err != nil {
		t.Fatalf("second cleanup: %v", err)
	}
	remaining, err := usersrepository.NewStore(store).CountAssets(actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if remaining != 100 {
		t.Fatalf("second cleanup should remove a-101 and keep referenced queue, remaining=%d", remaining)
	}
}

func TestCleanupExpiredArchivedAssetsSkipsReferencedAssets(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var guardErr error
	svc := newAssetGuardTestService(t, store, func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
		if guardErr != nil {
			return nil, guardErr
		}
		for _, check := range checks {
			if check.AssetID == "archived-used" {
				return []AssetUseConflict{{AssetID: check.AssetID, CanvasIDs: []string{"c1"}, Scopes: []string{"preview"}}}, nil
			}
		}
		return nil, nil
	})
	actor := usersdto.AuthUser{ID: "asset-owner-4", Username: "owner"}
	old := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339Nano)
	for _, id := range []string{"archived-used", "archived-free"} {
		if _, err := svc.UpsertCurrentAssetJSON(actor, "", assetJSON(id, id, "archived", "resource:res-"+id, old)); err != nil {
			t.Fatal(err)
		}
	}
	// 引用查询故障：显式返回错误且不删除任何素材。
	guardErr = errors.New("guard unavailable")
	if err := svc.CleanupExpiredArchivedAssets(store); err == nil || !strings.Contains(err.Error(), "guard unavailable") {
		t.Fatalf("cleanup guard error = %v", err)
	}
	rows, _ := usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{"archived-used", "archived-free"})
	if len(rows) != 2 {
		t.Fatalf("cleanup must not delete on guard failure, remaining=%d", len(rows))
	}
	guardErr = nil
	if err := svc.CleanupExpiredArchivedAssets(store); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	rows, _ = usersrepository.NewStore(store).AssetsForUserIDsTx(store, actor.ID, []string{"archived-used", "archived-free"})
	if len(rows) != 1 || rows[0].ID != "archived-used" {
		t.Fatalf("referenced archived asset must be retained, rows=%+v", rows)
	}
}

// TestUpsertAssetKindChangeOrMissingPayloadKindTriggersGuard 验证更新素材时变更 kind（例如 text→image
// 或 image→video）以及旧 payload 缺失 kind 字段时，均不能绕过引用守卫，被画布引用时必须返回 asset_in_use。
func TestUpsertAssetKindChangeOrMissingPayloadKindTriggersGuard(t *testing.T) {
	store := testdb.OpenTestDB(t)
	guardCalls := 0
	svc := newAssetGuardTestService(t, store, func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
		guardCalls++
		return []AssetUseConflict{{AssetID: checks[0].AssetID, CanvasIDs: []string{"c1"}, Scopes: []string{"primary"}}}, nil
	})
	actor := usersdto.AuthUser{ID: "asset-owner-kind-change", Username: "owner"}

	// 1. 文本素材改 kind 为 image（即便都不含 resourceId）必须触发守卫并被拦截。
	textRaw, _ := json.Marshal(map[string]any{
		"id": "kind-a1", "kind": "text", "title": "文本", "status": "confirmed", "data": map[string]any{"content": "hello"},
	})
	if _, err := svc.UpsertCurrentAssetJSON(actor, "", textRaw); err != nil {
		t.Fatal(err)
	}
	imageNoResRaw, _ := json.Marshal(map[string]any{
		"id": "kind-a1", "kind": "image", "title": "图", "status": "confirmed", "data": map[string]any{"content": "hello"},
	})
	_, err := svc.UpsertCurrentAssetJSON(actor, "kind-a1", imageNoResRaw)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse || guardCalls != 1 {
		t.Fatalf("changing kind text->image must trigger guard: err=%v guardCalls=%d", err, guardCalls)
	}

	// 2. image 素材改 kind 为 video（保持同一 resourceId）同样必须触发守卫。
	if _, err := svc.UpsertCurrentAssetJSON(actor, "", assetJSON("kind-a2", "图", "confirmed", "resource:res-same", "")); err != nil {
		t.Fatal(err)
	}
	videoSameResRaw, _ := json.Marshal(map[string]any{
		"id": "kind-a2", "kind": "video", "title": "图", "status": "confirmed",
		"data": map[string]any{"storageKey": "resource:res-same"},
	})
	_, err = svc.UpsertCurrentAssetJSON(actor, "kind-a2", videoSameResRaw)
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse || guardCalls != 2 {
		t.Fatalf("changing kind image->video with same resource must trigger guard: err=%v guardCalls=%d", err, guardCalls)
	}

	// 3. 文本素材库中历史 payload 缺失 kind 字段时，fail-closed 触发守卫而非跳过校验。
	if err := store.Model(&usersmodel.Asset{}).Where("id = ?", "kind-a1").
		Update("payload", `{"id":"kind-a1","data":{"content":"hello"}}`).Error; err != nil {
		t.Fatal(err)
	}
	_, err = svc.UpsertCurrentAssetJSON(actor, "kind-a1", textRaw)
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse || guardCalls != 3 {
		t.Fatalf("missing payload kind must fail-closed into guard: err=%v guardCalls=%d", err, guardCalls)
	}
}

// TestDeleteCurrentAssetsPurgeSkipsCanvasGuardAndProtectsOfficialAndActiveTasks 验证二次确认强删（purge=true）：
// 1) 跳过画布/历史引用拦截，删除素材并释放仅由本素材/画布引用的 resources 行、写入物理删除 outbox；
// 2) 仍保留被其他未删素材复用的资源，且绝不越权删除跨用户资源；
// 3) 仍保护官方素材库（official_assets）与在途生成任务（ActiveTaskResourceIDsTx），命中直接 409 回滚。
func TestDeleteCurrentAssetsPurgeSkipsCanvasGuardAndProtectsOfficialAndActiveTasks(t *testing.T) {
	store := testdb.OpenTestDB(t)
	guardCalls := 0
	var activeTaskIDs []string
	svc := New(store, Deps{
		Storage:                storageMod.NewRuntime(),
		RequireStorageWritable: func(string) error { return nil },
		RuntimePolicy: func(*gorm.DB) (settingssvc.RuntimeResourcePolicy, error) {
			return settingssvc.RuntimeResourcePolicy{AssetCount: 1000, StructuredDataMB: 100, RecycleBinRetentionDays: 1}, nil
		},
		CanvasBytes:       func(tx *gorm.DB, userID string) (int64, error) { return 0, nil },
		AssetMutationLock: func(tx *gorm.DB, userID string) error { return nil },
		AssetUseGuard: func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error) {
			guardCalls++
			return []AssetUseConflict{{AssetID: checks[0].AssetID, CanvasIDs: []string{"canvas-1"}, Scopes: []string{"primary"}}}, nil
		},
		ActiveTaskResourceIDsTx: func(tx *gorm.DB, userID string, resourceIDs []string) ([]string, error) {
			out := make([]string, 0)
			for _, id := range resourceIDs {
				for _, active := range activeTaskIDs {
					if id == active {
						out = append(out, id)
					}
				}
			}
			return out, nil
		},
	})
	actor := usersdto.AuthUser{ID: "asset-purge-owner", Username: "owner"}
	now := time.Now().UTC()
	seedRes := func(id, userID string) {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: id, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "purge-assets/" + id + ".png", MimeType: "image/png", Size: 64,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed resource %s: %v", id, err)
		}
	}
	seedRes("res-purge-only", actor.ID)
	seedRes("res-shared-asset", actor.ID)
	seedRes("res-foreign", "other-user")
	seedRes("res-official", actor.ID)
	seedRes("res-active-task", actor.ID)

	for _, item := range []struct{ id, res string }{
		{"a-purge", "res-purge-only"},
		{"a-shared-1", "res-shared-asset"},
		{"a-foreign", "res-foreign"},
		{"a-official", "res-official"},
		{"a-task", "res-active-task"},
	} {
		if _, err := svc.UpsertCurrentAssetJSON(actor, "", assetJSON(item.id, item.id, "confirmed", "resource:"+item.res, "")); err != nil {
			t.Fatalf("seed asset %s: %v", item.id, err)
		}
	}
	// 直接写入第二条引用同一 res-shared-asset 的素材（模拟封面/跨类型复用，避开 Upsert 主资源去重）。
	if err := usersrepository.NewStore(store).SaveAssetRow(&usersdto.Asset{
		ID: "a-shared-2", UserID: actor.ID, Kind: "image", Title: "共享复用素材", Status: usersdto.AssetStatusConfirmed,
		CoverURL:  "/api/resources/res-shared-asset/file",
		Payload:   string(assetJSON("a-shared-2", "共享复用素材", "confirmed", "resource:res-shared-asset", "")),
		CreatedAt: now.Format(time.RFC3339Nano), UpdatedAt: now.Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatalf("seed shared asset 2: %v", err)
	}
	// 模拟画布文档引用 res-purge-only。
	if err := database.SyncResourceReferencesTx(store, storagedto.ResourceReferenceOwnerCanvasProject, actor.ID+"/canvas-1", actor.ID, []string{"res-purge-only"}, now); err != nil {
		t.Fatal(err)
	}
	// 1) purge=false 走 AssetUseGuard 拦截。
	if err := svc.DeleteCurrentAssets(actor, []string{"a-purge"}, false); err == nil || guardCalls != 1 {
		t.Fatalf("purge=false must call AssetUseGuard and reject: err=%v guardCalls=%d", err, guardCalls)
	}
	// 2) purge=true 跳过画布引用拦截：删除 a-purge、a-shared-1、a-foreign；
	//    res-purge-only 进入删除 outbox 且清理画布引用；res-shared-asset 因 a-shared-2 复用而保留；res-foreign 因跨用户跳过保留。
	if err := svc.DeleteCurrentAssets(actor, []string{"a-purge", "a-shared-1", "a-foreign"}, true); err != nil {
		t.Fatalf("purge=true failed: %v", err)
	}
	if guardCalls != 1 {
		t.Fatalf("purge=true must skip AssetUseGuard, guardCalls=%d", guardCalls)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-purge-only"); err == nil {
		t.Fatal("purged resource with only canvas reference must be soft-deleted immediately")
	}
	var jobCount int64
	if err := store.Table("resource_deletion_jobs").Where("resource_id = ?", "res-purge-only").Count(&jobCount).Error; err != nil || jobCount != 1 {
		t.Fatalf("expected 1 deletion outbox job for res-purge-only, got count=%d err=%v", jobCount, err)
	}
	var remainingCanvasRefs int64
	if err := store.Table("resource_references").Where("resource_id = ? AND owner_type = ?", "res-purge-only", storagedto.ResourceReferenceOwnerCanvasProject).Count(&remainingCanvasRefs).Error; err != nil || remainingCanvasRefs != 0 {
		t.Fatalf("purged resource canvas references should be detached, count=%d err=%v", remainingCanvasRefs, err)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-shared-asset"); err != nil {
		t.Fatalf("resource shared by another asset must stay ready: %v", err)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-foreign"); err != nil {
		t.Fatalf("foreign user resource must not be deleted: %v", err)
	}

	// 3) 官方素材保护：即便 purge=true 也不得删除被官方素材库引用的素材。
	if err := store.Create(&usersmodel.OfficialAsset{
		ID: "official-1", Title: "官方", Type: usersdto.OfficialAssetTypeImage,
		CoverURL: "/api/resources/res-official/file", CreatedAt: now.Format(time.RFC3339), UpdatedAt: now.Format(time.RFC3339),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := storagerepository.NewStore(store).ReplaceResourceReferencesTx(
		context.Background(), store, storagedto.ResourceReferenceOwnerOfficialAsset, "official-1", "", []string{"res-official"}, now,
	); err != nil {
		t.Fatal(err)
	}
	var appErr *kernel.AppError
	if err := svc.DeleteCurrentAssets(actor, []string{"a-official"}, true); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse {
		t.Fatalf("official asset protection must block purge=true: err=%v", err)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-official"); err != nil {
		t.Fatalf("official referenced resource must stay ready: %v", err)
	}

	// 4) 在途任务保护：即便 purge=true 也不得删除被进行中生成任务引用的素材。
	activeTaskIDs = []string{"res-active-task"}
	if err := svc.DeleteCurrentAssets(actor, []string{"a-task"}, true); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse {
		t.Fatalf("active task protection must block purge=true: err=%v", err)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-active-task"); err != nil {
		t.Fatalf("active task referenced resource must stay ready: %v", err)
	}
}
