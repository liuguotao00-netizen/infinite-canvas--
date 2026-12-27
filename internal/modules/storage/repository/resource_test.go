package repository

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	"mfncanvas/internal/platform/kernel"
)

func strPtr(v string) *string { return &v }

func TestResourceCRUDUploadKeyIdempotencyAndListing(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db).WithContext(context.Background())
	now := time.Now().UTC()

	r1 := &storagedto.Resource{
		ID: "res-crud-1", UserID: "u-res-1", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "u-res-1/a.png", MimeType: "image/png", Size: 1024,
		UploadKey: strPtr("uk-1"), CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
	}
	if err := store.CreateResource(r1); err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	// 同 uploadKey 幂等插入返回 inserted=false 且不报冲突错误。
	dup := *r1
	dup.ID = "res-crud-1-dup"
	inserted, err := store.CreateResourceOnConflictDoNothingTx(db, &dup)
	if err != nil || inserted {
		t.Fatalf("duplicate CreateResourceOnConflictDoNothingTx = (%v, %v), want (false, nil)", inserted, err)
	}

	r2 := &storagedto.Resource{
		ID: "res-crud-2", UserID: "u-res-1", Kind: "video", Status: storagedto.ResourceStatusPending,
		Provider: "s3", Endpoint: "https://s3.example", Bucket: "b1", ObjectKey: "u-res-1/b.mp4",
		MimeType: "video/mp4", Size: 4096, UploadKey: strPtr("uk-2"), CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute),
	}
	inserted, err = store.CreateResourceOnConflictDoNothingTx(db, r2)
	if err != nil || !inserted {
		t.Fatalf("new CreateResourceOnConflictDoNothingTx = (%v, %v), want (true, nil)", inserted, err)
	}

	rOtherUser := &storagedto.Resource{
		ID: "res-crud-other", UserID: "u-res-2", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "u-res-2/c.png", MimeType: "image/png", Size: 512,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateResource(rOtherUser); err != nil {
		t.Fatal(err)
	}

	got, err := store.GetResource("res-crud-1")
	if err != nil || got.ObjectKey != "u-res-1/a.png" {
		t.Fatalf("GetResource = (%+v, %v)", got, err)
	}
	byKey, err := store.GetResourceByUploadKey("u-res-1", "uk-1")
	if err != nil || byKey.ID != "res-crud-1" {
		t.Fatalf("GetResourceByUploadKey = (%+v, %v)", byKey, err)
	}
	if _, err := store.GetResourceForUser("u-res-2", "res-crud-1"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-user GetResourceForUser err = %v, want ErrRecordNotFound", err)
	}

	// 批量查询自动去重、跳过空白且严格按 user_id 隔离。
	batch, err := store.ResourcesForUserIDsTx(db, "u-res-1", []string{"res-crud-1", "  ", "res-crud-1", "res-crud-other", "res-crud-2"})
	if err != nil || len(batch) != 2 {
		t.Fatalf("ResourcesForUserIDsTx = (%d, %v), want 2", len(batch), err)
	}

	// ListResources 支持多条件过滤。
	items, total, err := store.ListResources(kernel.Query{UserID: "u-res-1", Type: "video", Provider: "s3", Keyword: "b.mp4", Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "res-crud-2" {
		t.Fatalf("ListResources filtered = (len=%d total=%d err=%v)", len(items), total, err)
	}

	// DeleteResourceRow 硬删后不再可查。
	if err := store.DeleteResourceRow("res-crud-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetResource("res-crud-2"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted row still found: err=%v", err)
	}
}

func TestResourceQuotaAndStorageStats(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()

	// 两条 ready 资源共享同一物理对象键：逻辑占用为 2000，物理去重占用应为 1000。
	resources := []storagedto.Resource{
		{ID: "res-stat-1", UserID: "u-quota-1", Kind: "image", Status: storagedto.ResourceStatusReady, Provider: "local", ObjectKey: "shared/img.png", Size: 1000, CreatedAt: now, UpdatedAt: now},
		{ID: "res-stat-2", UserID: "u-quota-2", Kind: "image", Status: storagedto.ResourceStatusReady, Provider: "", ObjectKey: "shared/img.png", Size: 1000, CreatedAt: now, UpdatedAt: now},
		{ID: "res-stat-3", UserID: "u-quota-1", Kind: "video", Status: storagedto.ResourceStatusReady, Provider: "s3", Endpoint: "https://s3.example", Bucket: "media", ObjectKey: "v/1.mp4", Size: 3000, CreatedAt: now, UpdatedAt: now},
		{ID: "res-stat-pending", UserID: "u-quota-1", Kind: "image", Status: storagedto.ResourceStatusPending, Provider: "local", ObjectKey: "p/1.png", Size: 9999, CreatedAt: now, UpdatedAt: now},
		{ID: "res-stat-deleted", UserID: "u-quota-1", Kind: "image", Status: storagedto.ResourceStatusDeleted, Provider: "local", ObjectKey: "d/1.png", Size: 8888, CreatedAt: now, UpdatedAt: now},
	}
	for i := range resources {
		if err := store.CreateResource(&resources[i]); err != nil {
			t.Fatal(err)
		}
	}

	// 配额统计仅计算 ready 资源。
	used, err := store.SumResourceBytesByUser("u-quota-1")
	if err != nil || used != 4000 {
		t.Fatalf("SumResourceBytesByUser = (%d, %v), want 4000", used, err)
	}

	summary, err := store.ResourceStorageSummaryStats()
	if err != nil {
		t.Fatal(err)
	}
	if summary.ReadyCount != 3 || summary.PhysicalBytes != 4000 || summary.LocalBytes != 1000 || summary.RemoteBytes != 3000 {
		t.Fatalf("ResourceStorageSummaryStats = %+v, want ready=3 physical=4000 local=1000 remote=3000", summary)
	}
	kindStats, err := store.ResourceKindStats()
	if err != nil || len(kindStats) != 2 {
		t.Fatalf("ResourceKindStats = (%+v, %v)", kindStats, err)
	}
	providerStats, err := store.ResourceProviderStats()
	if err != nil || len(providerStats) != 2 {
		t.Fatalf("ResourceProviderStats = (%+v, %v)", providerStats, err)
	}

	// 扩容授权：有效 + 过期 + 撤销校验。
	activeExp := now.Add(24 * time.Hour).Format(time.RFC3339)
	expiredExp := now.Add(-time.Hour).Format(time.RFC3339)
	if err := store.CreateUserStorageGrant(&storagedto.UserStorageGrant{
		ID: "grant-active", UserID: "u-quota-1", Source: "admin", Bytes: 2048,
		StartsAt: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: activeExp, CreatedAt: now.Format(time.RFC3339), ReferenceKey: "ref-active",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateUserStorageGrant(&storagedto.UserStorageGrant{
		ID: "grant-expired", UserID: "u-quota-1", Source: "admin", Bytes: 4096,
		StartsAt: now.Add(-2 * time.Hour).Format(time.RFC3339), ExpiresAt: expiredExp, CreatedAt: now.Format(time.RFC3339), ReferenceKey: "ref-expired",
	}); err != nil {
		t.Fatal(err)
	}
	grantBytes, nextExpiry, err := store.SumActiveStorageGrantBytes("u-quota-1", now)
	if err != nil || grantBytes != 2048 || nextExpiry == nil {
		t.Fatalf("SumActiveStorageGrantBytes = (%d, %v, %v), want 2048", grantBytes, nextExpiry, err)
	}
	revoked, err := store.RevokeUserStorageGrant("grant-active", "admin-1", "收回", now)
	if err != nil || revoked.RevokedAt == "" {
		t.Fatalf("RevokeUserStorageGrant = (%+v, %v)", revoked, err)
	}
	grantBytes, _, err = store.SumActiveStorageGrantBytes("u-quota-1", now)
	if err != nil || grantBytes != 0 {
		t.Fatalf("after revoke grantBytes = (%d, %v), want 0", grantBytes, err)
	}

	// 超限状态打标与清除。
	if err := store.MarkUserStorageOverLimit("u-quota-1", now); err != nil {
		t.Fatal(err)
	}
	state, err := store.GetUserStorageState("u-quota-1")
	if err != nil || state == nil || state.OverLimitSince == "" {
		t.Fatalf("MarkUserStorageOverLimit state = (%+v, %v)", state, err)
	}
	if err := store.ClearUserStorageOverLimit("u-quota-1", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	state, err = store.GetUserStorageState("u-quota-1")
	if err != nil || state == nil || state.OverLimitSince != "" {
		t.Fatalf("ClearUserStorageOverLimit state = (%+v, %v)", state, err)
	}

	// 日上传配额 + 活跃预留总配额复核与回滚。
	resv := storagemodel.UploadReservation{
		ID: "up-resv-1", UserID: "u-quota-1", Size: 500, ReservedBytes: 500, Day: "2026-12-24",
		Kind: "upload", Status: storagedto.UploadReservationStatusActive,
		ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339),
	}
	if err := db.Create(&resv).Error; err != nil {
		t.Fatal(err)
	}
	// used(4000) + reserved(500) + incoming(600) = 5100 > totalLimit(5000)，必须回滚日上传计数。
	if err := store.ReserveDailyUploadWithinQuota("u-quota-1", "2026-12-24", 600, 10_000, 5000); !errors.Is(err, ErrStorageQuotaExceeded) {
		t.Fatalf("expected ErrStorageQuotaExceeded, got %v", err)
	}
	if daily, err := store.GetDailyUploadBytes("u-quota-1", "2026-12-24"); err != nil || daily != 0 {
		t.Fatalf("failed total quota must rollback daily usage: daily=%d err=%v", daily, err)
	}
	if err := store.ReserveDailyUploadWithinQuota("u-quota-1", "2026-12-24", 400, 500, 5000); err != nil {
		t.Fatalf("within quota reserve failed: %v", err)
	}
	if err := store.ReserveDailyUploadWithinQuota("u-quota-1", "2026-12-24", 200, 500, 5000); !errors.Is(err, ErrDailyUploadLimitExceeded) {
		t.Fatalf("expected ErrDailyUploadLimitExceeded, got %v", err)
	}
}

func TestResourceSoftDeleteAndStaleUnreadyClaim(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()
	staleAt := now.Add(-2 * time.Hour)

	res := storagedto.Resource{
		ID: "res-del-1", UserID: "u-del-1", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "s3", Endpoint: "https://s3.example", Bucket: "b1", ObjectKey: "u-del-1/del.png",
		Size: 2048, CreatedAt: staleAt, UpdatedAt: staleAt,
	}
	if err := store.CreateResource(&res); err != nil {
		t.Fatal(err)
	}
	offload := storagedto.ResourceOffloadJob{
		ID: "off-del-1", UserID: "u-del-1", ResourceID: res.ID, LocalObjectKey: "local/del.png",
		TargetProvider: "s3", TargetObjectKey: "u-del-1/del.png", Status: storagedto.ResourceOffloadPending,
		NextAttemptAt: staleAt, CreatedAt: staleAt, UpdatedAt: staleAt,
	}
	if err := store.EnqueueResourceOffloadJob(&offload, map[string]any{"status": storagedto.ResourceOffloadPending}); err != nil {
		t.Fatal(err)
	}

	delJob := storagemodel.ResourceDeletionJob{
		ID: "deljob-1", UserID: "u-del-1", ResourceID: res.ID, Provider: "s3", Endpoint: "https://s3.example",
		Bucket: "b1", ObjectKey: "u-del-1/del.png", Status: storagedto.ResourceDeletionStatusPending,
		NextAttemptAt: staleAt, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.SoftDeleteResourcesWithJobs([]storagedto.Resource{res}, []storagemodel.ResourceDeletionJob{delJob}); err != nil {
		t.Fatalf("SoftDeleteResourcesWithJobs: %v", err)
	}

	// 软删后 GetResource 与管理列表默认隐藏，且不再计入对象引用。
	if _, err := store.GetResource(res.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("soft-deleted resource should be hidden: err=%v", err)
	}
	referenced, err := store.ResourceStorageIdentityReferenced("s3", "https://s3.example", "b1", "u-del-1/del.png")
	if err != nil || referenced {
		t.Fatalf("soft-deleted identity referenced = (%v, %v), want false", referenced, err)
	}
	var offRow storagemodel.ResourceOffloadJob
	if err := db.Where("id = ?", offload.ID).First(&offRow).Error; err != nil || offRow.Status != storagedto.ResourceOffloadCancelled {
		t.Fatalf("offload job should be cancelled on soft delete: %+v err=%v", offRow, err)
	}

	// 删除队列认领 → 重试 → 再认领 → 完成。
	claimed, err := store.ClaimNextResourceDeletionJob("worker-1", time.Minute)
	if err != nil || claimed == nil || claimed.ID != "deljob-1" || claimed.Attempts != 1 {
		t.Fatalf("ClaimNextResourceDeletionJob = (%+v, %v)", claimed, err)
	}
	if err := store.RetryResourceDeletionJob(claimed.ID, "worker-1", "temp network", now.Add(-time.Second)); err != nil {
		t.Fatalf("RetryResourceDeletionJob: %v", err)
	}
	claimed2, err := store.ClaimNextResourceDeletionJob("worker-2", time.Minute)
	if err != nil || claimed2 == nil || claimed2.Attempts != 2 || claimed2.LeaseOwner != "worker-2" {
		t.Fatalf("second ClaimNextResourceDeletionJob = (%+v, %v)", claimed2, err)
	}
	if err := store.CompleteResourceDeletionJob(claimed2.ID, "worker-2"); err != nil {
		t.Fatalf("CompleteResourceDeletionJob: %v", err)
	}
	if none, err := store.ClaimNextResourceDeletionJob("worker-2", time.Minute); err != nil || none != nil {
		t.Fatalf("completed deletion job should be gone: (%+v, %v)", none, err)
	}

	// 僵尸未就绪资源认领：有活跃上传预留时不得认领，无预留时认领并转为 deleted。
	staleBusy := storagedto.Resource{
		ID: "res-stale-busy", UserID: "u-del-1", Kind: "image", Status: storagedto.ResourceStatusPending,
		Provider: "local", ObjectKey: "stale/busy.png", Size: 100, CreatedAt: staleAt, UpdatedAt: staleAt,
	}
	staleFree := storagedto.Resource{
		ID: "res-stale-free", UserID: "u-del-1", Kind: "image", Status: storagedto.ResourceStatusFailed,
		Provider: "local", ObjectKey: "stale/free.png", Size: 100, CreatedAt: staleAt, UpdatedAt: staleAt.Add(time.Second),
	}
	if err := store.CreateResource(&staleBusy); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateResource(&staleFree); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&storagemodel.UploadReservation{
		ID: "resv-stale-busy", UserID: "u-del-1", ResourceID: staleBusy.ID, Size: 100, ReservedBytes: 100,
		Day: "2026-12-24", Kind: "upload", Status: storagedto.UploadReservationStatusActive,
		ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339),
	}).Error; err != nil {
		t.Fatal(err)
	}

	staleList, err := store.ListStaleUnreadyResources(now.Add(-time.Hour), time.Time{}, "", 10)
	if err != nil || len(staleList) != 2 || staleList[0].ID != staleBusy.ID || staleList[1].ID != staleFree.ID {
		t.Fatalf("ListStaleUnreadyResources = (%+v, %v)", staleList, err)
	}
	okBusy, err := store.ClaimStaleUnreadyResourceWithJobs(staleBusy.ID, now.Add(-time.Hour), now, nil)
	if err != nil || okBusy {
		t.Fatalf("busy stale resource must not be claimed: (%v, %v)", okBusy, err)
	}
	okFree, err := store.ClaimStaleUnreadyResourceWithJobs(staleFree.ID, now.Add(-time.Hour), now, nil)
	if err != nil || !okFree {
		t.Fatalf("free stale resource must be claimed: (%v, %v)", okFree, err)
	}
}

func TestResourceOffloadLifecycle(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()

	res := storagedto.Resource{
		ID: "res-off-1", UserID: "u-off-1", Kind: "video", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "local/vid.mp4", MimeType: "video/mp4", Size: 8192,
		PlaybackStatus: storagedto.PlaybackStatusReady, PlaybackObjectKey: "local/vid-play.mp4",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateResource(&res); err != nil {
		t.Fatal(err)
	}
	job := storagedto.ResourceOffloadJob{
		ID: "off-job-1", UserID: "u-off-1", ResourceID: res.ID, LocalObjectKey: "local/vid.mp4",
		TargetProvider: "s3", TargetEndpoint: "https://s3.example", TargetBucket: "b-cloud",
		TargetStorageSettingID: "stg-1", TargetObjectKey: "cloud/vid.mp4",
		Status: storagedto.ResourceOffloadPending, NextAttemptAt: now.Add(-time.Minute),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.EnqueueResourceOffloadJob(&job, map[string]any{"status": storagedto.ResourceOffloadPending}); err != nil {
		t.Fatalf("EnqueueResourceOffloadJob: %v", err)
	}

	claimed, attempts, err := store.ClaimNextResourceOffloadJob(now, now.Add(time.Minute), "offload-worker-a", "node-test")
	if err != nil || claimed == nil || attempts != 1 || claimed.LeaseOwner != "offload-worker-a" {
		t.Fatalf("ClaimNextResourceOffloadJob = (%+v, %d, %v)", claimed, attempts, err)
	}

	// 错误租约 owner 更新被 fencing 拒绝。
	fenced, err := store.UpdateResourceOffloadJobFenced(claimed.ID, "stale-worker", map[string]any{"status": storagedto.ResourceOffloadFailed})
	if err != nil || fenced {
		t.Fatalf("stale owner update must be rejected: (%v, %v)", fenced, err)
	}

	// CAS 切换至云端并清空播放副本字段。
	switched, err := store.SwitchResourceOffloadToCloud(res.ID, res.UserID, "local/vid.mp4", claimed, "s3", now)
	if err != nil || !switched {
		t.Fatalf("SwitchResourceOffloadToCloud = (%v, %v), want true", switched, err)
	}
	updatedRes, err := store.GetResource(res.ID)
	if err != nil || updatedRes.Provider != "s3" || updatedRes.ObjectKey != "cloud/vid.mp4" || updatedRes.PlaybackStatus != storagedto.PlaybackStatusNone || updatedRes.PlaybackObjectKey != "" {
		t.Fatalf("switched resource invalid: %+v err=%v", updatedRes, err)
	}

	deleteAfter := now.Add(-time.Second)
	fenced, err = store.UpdateResourceOffloadJobFenced(claimed.ID, "offload-worker-a", map[string]any{
		"status":             storagedto.ResourceOffloadDone,
		"local_delete_after": deleteAfter,
		"updated_at":         now,
	})
	if err != nil || !fenced {
		t.Fatalf("owner done update failed: (%v, %v)", fenced, err)
	}

	// 本地键已不再被本地资源引用，待清理列表返回该任务。
	stillLocal, err := store.ResourceLocalObjectReferenced("local/vid.mp4")
	if err != nil || stillLocal {
		t.Fatalf("ResourceLocalObjectReferenced = (%v, %v), want false", stillLocal, err)
	}
	dueCleanup, err := store.ListDoneResourceOffloadJobsForCleanup(now, "node-test", 10)
	if err != nil || len(dueCleanup) != 1 || dueCleanup[0].ID != claimed.ID {
		t.Fatalf("ListDoneResourceOffloadJobsForCleanup = (%+v, %v)", dueCleanup, err)
	}
	if err := store.MarkResourceOffloadLocalDeleted(claimed.ID, now); err != nil {
		t.Fatal(err)
	}
	dueAfter, err := store.ListDoneResourceOffloadJobsForCleanup(now, "node-test", 10)
	if err != nil || len(dueAfter) != 0 {
		t.Fatalf("after MarkResourceOffloadLocalDeleted due = (%+v, %v), want empty", dueAfter, err)
	}
}
