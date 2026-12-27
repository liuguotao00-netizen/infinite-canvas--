package repository

import (
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
)

func TestClaimNextResourceOffloadJobOriginAffinity(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)

	seed := []storagemodel.ResourceOffloadJob{
		{
			ID: "offload-node-b", UserID: "u1", ResourceID: "res-b", LocalObjectKey: "local/b.bin",
			OriginInstanceID: "node-b", TargetProvider: "s3", TargetObjectKey: "cloud/b.bin",
			Status: storagedto.ResourceOffloadPending, NextAttemptAt: now.Add(-3 * time.Minute),
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "offload-node-a", UserID: "u1", ResourceID: "res-a", LocalObjectKey: "local/a.bin",
			OriginInstanceID: "node-a", TargetProvider: "s3", TargetObjectKey: "cloud/a.bin",
			Status: storagedto.ResourceOffloadPending, NextAttemptAt: now.Add(-2 * time.Minute),
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "offload-legacy-empty", UserID: "u1", ResourceID: "res-empty", LocalObjectKey: "local/empty.bin",
			OriginInstanceID: "", TargetProvider: "s3", TargetObjectKey: "cloud/empty.bin",
			Status: storagedto.ResourceOffloadPending, NextAttemptAt: now.Add(-1 * time.Minute),
			CreatedAt: now, UpdatedAt: now,
		},
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatalf("seed offload jobs: %v", err)
	}

	// 即使 node-b 任务更早到期，node-a 也绝不能误抢 node-b 的本地兜底文件。
	first, attempts, err := store.ClaimNextResourceOffloadJob(now, now.Add(15*time.Minute), "worker-a-1", "node-a")
	if err != nil || first == nil {
		t.Fatalf("node-a first claim = %#v err=%v", first, err)
	}
	if first.ID != "offload-node-a" || attempts != 1 {
		t.Fatalf("node-a first claim got id=%s attempts=%d, want offload-node-a", first.ID, attempts)
	}

	// node-a 仍可兜底认领历史无归属（origin_instance_id == ''）任务。
	second, _, err := store.ClaimNextResourceOffloadJob(now, now.Add(15*time.Minute), "worker-a-2", "node-a")
	if err != nil || second == nil || second.ID != "offload-legacy-empty" {
		t.Fatalf("node-a second claim = %#v err=%v", second, err)
	}

	// 再次尝试认领时，仅剩 node-b 的任务，node-a 必须返回 nil。
	third, _, err := store.ClaimNextResourceOffloadJob(now, now.Add(15*time.Minute), "worker-a-3", "node-a")
	if err != nil || third != nil {
		t.Fatalf("node-a must not claim node-b job: got=%#v err=%v", third, err)
	}

	// node-b 可以准确认领属于自己的任务。
	nodeBJob, _, err := store.ClaimNextResourceOffloadJob(now, now.Add(15*time.Minute), "worker-b-1", "node-b")
	if err != nil || nodeBJob == nil || nodeBJob.ID != "offload-node-b" {
		t.Fatalf("node-b claim = %#v err=%v", nodeBJob, err)
	}

	// 验证 done 任务本地清理同样遵守 origin_instance_id 亲和，防止异机误标 local_deleted_at。
	deleteAfter := now.Add(-time.Minute)
	doneRows := []storagemodel.ResourceOffloadJob{
		{
			ID: "done-a", UserID: "u1", ResourceID: "res-done-a", LocalObjectKey: "local/done-a.bin",
			OriginInstanceID: "node-a", TargetProvider: "s3", TargetObjectKey: "cloud/done-a.bin",
			Status: storagedto.ResourceOffloadDone, NextAttemptAt: now, LocalDeleteAfter: &deleteAfter,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "done-b", UserID: "u1", ResourceID: "res-done-b", LocalObjectKey: "local/done-b.bin",
			OriginInstanceID: "node-b", TargetProvider: "s3", TargetObjectKey: "cloud/done-b.bin",
			Status: storagedto.ResourceOffloadDone, NextAttemptAt: now, LocalDeleteAfter: &deleteAfter,
			CreatedAt: now, UpdatedAt: now,
		},
	}
	if err := db.Create(&doneRows).Error; err != nil {
		t.Fatalf("seed done offload jobs: %v", err)
	}
	listA, err := store.ListDoneResourceOffloadJobsForCleanup(now, "node-a", 10)
	if err != nil || len(listA) != 1 || listA[0].ID != "done-a" {
		t.Fatalf("node-a cleanup list = %#v err=%v", listA, err)
	}
}

func TestClaimNextResourceOffloadJobConcurrentSkipLocked(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)

	const total = 12
	for i := 0; i < total; i++ {
		job := storagemodel.ResourceOffloadJob{
			ID: fmt.Sprintf("offload-conc-%02d", i), UserID: "u1",
			ResourceID: fmt.Sprintf("res-conc-%02d", i), LocalObjectKey: fmt.Sprintf("local/%02d.bin", i),
			OriginInstanceID: "node-a", TargetProvider: "s3", TargetObjectKey: fmt.Sprintf("cloud/%02d.bin", i),
			Status: storagedto.ResourceOffloadPending, NextAttemptAt: now.Add(-time.Duration(total-i) * time.Second),
			CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&job).Error; err != nil {
			t.Fatalf("seed job %d: %v", i, err)
		}
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	claimed := make([]string, total)
	errs := make([]error, total)
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			job, _, err := store.ClaimNextResourceOffloadJob(now, now.Add(15*time.Minute), fmt.Sprintf("w-%02d", idx), "node-a")
			if err != nil {
				errs[idx] = err
				return
			}
			if job != nil {
				claimed[idx] = job.ID
			}
		}(i)
	}
	close(start)
	wg.Wait()

	seen := map[string]int{}
	for i := 0; i < total; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d claim error: %v", i, errs[i])
		}
		if claimed[i] == "" {
			t.Fatalf("worker %d claimed nil, SKIP LOCKED should allow every worker to claim a distinct job", i)
		}
		seen[claimed[i]]++
	}
	if len(seen) != total {
		t.Fatalf("unique claimed offload jobs = %d, want %d (seen=%v)", len(seen), total, seen)
	}
}

func TestClaimNextResourceDeletionJobConcurrentSkipLocked(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)

	const total = 12
	for i := 0; i < total; i++ {
		job := storagemodel.ResourceDeletionJob{
			ID: fmt.Sprintf("rdel-conc-%02d", i), UserID: "u1",
			ResourceID: fmt.Sprintf("res-del-%02d", i), Provider: "local",
			ObjectKey: fmt.Sprintf("local/del-%02d.bin", i),
			Status:    storagedto.ResourceDeletionStatusPending, NextAttemptAt: now.Add(-time.Duration(total-i) * time.Second),
			CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&job).Error; err != nil {
			t.Fatalf("seed deletion job %d: %v", i, err)
		}
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	claimed := make([]string, total)
	errs := make([]error, total)
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			job, err := store.ClaimNextResourceDeletionJob(fmt.Sprintf("delw-%02d", idx), 5*time.Minute)
			if err != nil {
				errs[idx] = err
				return
			}
			if job != nil {
				claimed[idx] = job.ID
			}
		}(i)
	}
	close(start)
	wg.Wait()

	seen := map[string]int{}
	for i := 0; i < total; i++ {
		if errs[i] != nil {
			t.Fatalf("deletion worker %d error: %v", i, errs[i])
		}
		if claimed[i] == "" {
			t.Fatalf("deletion worker %d claimed nil, SKIP LOCKED should claim distinct job", i)
		}
		seen[claimed[i]]++
	}
	if len(seen) != total {
		t.Fatalf("unique claimed deletion jobs = %d, want %d (seen=%v)", len(seen), total, seen)
	}
}

// TestFailStaleOrphanOffloadJobsProtectsActiveLease 验证 H-C5：
// 1) created_at > 24h 但仍在活跃租约内（lease_expires_at > now）的在途补传任务绝不被误杀；
// 2) created_at > 24h 但近 24h 内有更新（updated_at >= cutoff）的任务不被误杀；
// 3) updated_at < cutoff 且（lease_expires_at IS NULL 或已过期）的异机失联任务被精准收敛为 failed。
func TestFailStaleOrphanOffloadJobsProtectsActiveLease(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	cutoff := now.Add(-24 * time.Hour)
	oldTime := now.Add(-48 * time.Hour)
	futureLease := now.Add(10 * time.Minute)
	expiredLease := now.Add(-10 * time.Minute)

	jobs := []storagemodel.ResourceOffloadJob{
		{
			// 活跃租约：即使创建与更新时间都很久，但租约尚未到期，绝不能误杀。
			ID: "offload-active-lease", UserID: "u1", ResourceID: "res-active", LocalObjectKey: "local/active.bin",
			TargetProvider: "s3", TargetObjectKey: "cloud/active.bin",
			Status: storagedto.ResourceOffloadProcessing, OriginInstanceID: "node-dead",
			LeaseOwner: "worker-alive", LeaseExpiresAt: &futureLease,
			NextAttemptAt: oldTime, CreatedAt: oldTime, UpdatedAt: oldTime,
		},
		{
			// 近期更新：created_at 超过 24h 但 updated_at 在 24h 内，绝不能误杀。
			ID: "offload-recent-update", UserID: "u1", ResourceID: "res-recent", LocalObjectKey: "local/recent.bin",
			TargetProvider: "s3", TargetObjectKey: "cloud/recent.bin",
			Status: storagedto.ResourceOffloadPending, OriginInstanceID: "node-dead",
			NextAttemptAt: now, CreatedAt: oldTime, UpdatedAt: now.Add(-time.Hour),
		},
		{
			// 真正失联（租约已过期且 updated_at < cutoff）：应被收敛为 failed。
			ID: "offload-stale-expired-lease", UserID: "u1", ResourceID: "res-stale-1", LocalObjectKey: "local/stale1.bin",
			TargetProvider: "s3", TargetObjectKey: "cloud/stale1.bin",
			Status: storagedto.ResourceOffloadProcessing, OriginInstanceID: "node-dead",
			LeaseOwner: "worker-gone", LeaseExpiresAt: &expiredLease,
			NextAttemptAt: oldTime, CreatedAt: oldTime, UpdatedAt: oldTime,
		},
		{
			// 真正失联（无租约且 updated_at < cutoff）：应被收敛为 failed。
			ID: "offload-stale-no-lease", UserID: "u1", ResourceID: "res-stale-2", LocalObjectKey: "local/stale2.bin",
			TargetProvider: "s3", TargetObjectKey: "cloud/stale2.bin",
			Status: storagedto.ResourceOffloadPending, OriginInstanceID: "node-dead",
			NextAttemptAt: oldTime, CreatedAt: oldTime, UpdatedAt: oldTime,
		},
	}
	for i := range jobs {
		if err := db.Create(&jobs[i]).Error; err != nil {
			t.Fatalf("seed offload job %s: %v", jobs[i].ID, err)
		}
	}

	affected, err := store.FailStaleOrphanOffloadJobs(cutoff, "node-current", 100)
	if err != nil {
		t.Fatalf("FailStaleOrphanOffloadJobs: %v", err)
	}
	if affected != 2 {
		t.Fatalf("affected = %d, want 2", affected)
	}

	statusOf := func(id string) storagedto.ResourceOffloadStatus {
		var row storagemodel.ResourceOffloadJob
		if err := db.First(&row, "id = ?", id).Error; err != nil {
			t.Fatalf("reload %s: %v", id, err)
		}
		return row.Status
	}
	if got := statusOf("offload-active-lease"); got != storagedto.ResourceOffloadProcessing {
		t.Fatalf("active lease offload job must NOT be killed, got status=%s", got)
	}
	if got := statusOf("offload-recent-update"); got != storagedto.ResourceOffloadPending {
		t.Fatalf("recently updated offload job must NOT be killed, got status=%s", got)
	}
	if got := statusOf("offload-stale-expired-lease"); got != storagedto.ResourceOffloadFailed {
		t.Fatalf("stale expired-lease job should be failed, got status=%s", got)
	}
	if got := statusOf("offload-stale-no-lease"); got != storagedto.ResourceOffloadFailed {
		t.Fatalf("stale no-lease job should be failed, got status=%s", got)
	}
}
