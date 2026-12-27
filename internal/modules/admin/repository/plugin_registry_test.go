package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestPluginRegistryStoreCRUDAndMonotonicRevision(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewPluginRegistryStore(db)
	ctx := context.Background()

	// 1. 空表初始状态。
	entries, maxRev, err := store.ListEntries(ctx)
	if err != nil {
		t.Fatalf("ListEntries(empty): %v", err)
	}
	if len(entries) != 0 || maxRev != 0 {
		t.Fatalf("empty table expected entries=0 maxRev=0, got entries=%d maxRev=%d", len(entries), maxRev)
	}
	if _, err := store.GetBlob(ctx, sha256Hex([]byte("missing"))); !errors.Is(err, pluginruntime.ErrBlobNotFound) {
		t.Fatalf("missing blob expected ErrBlobNotFound, got %v", err)
	}

	// 2. 写入首个条目与包体，校验单调版本号与纳秒时间戳保真。
	blobA := []byte("zip-bytes-plugin-alpha-v1")
	digestA := sha256Hex(blobA)
	installedAt := time.Date(2026, 12, 25, 6, 30, 15, 123456789, time.UTC)
	updatedAt := installedAt.Add(5 * time.Second)
	rev1, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
		ID:            "alpha-proto",
		Source:        pluginruntime.OriginUploaded,
		FileName:      "alpha-v1.yingce-plugin",
		PackageSHA256: digestA,
		ManifestJSON:  `{"id":"alpha-proto","version":"1.0.0"}`,
		HistoryJSON:   `[]`,
		InstalledAt:   installedAt,
		UpdatedAt:     updatedAt,
	}, blobA, 0)
	if err != nil {
		t.Fatalf("UpsertEntryAndBlob alpha v1: %v", err)
	}
	if rev1 != 1 {
		t.Fatalf("first revision want 1, got %d", rev1)
	}
	gotBlobA, err := store.GetBlob(ctx, digestA)
	if err != nil || !bytes.Equal(gotBlobA, blobA) {
		t.Fatalf("GetBlob alpha: err=%v equal=%v", err, bytes.Equal(gotBlobA, blobA))
	}

	// 3. 相同 SHA-256 重复写入包体应走 ON CONFLICT DO NOTHING 幂等不报错，revision 递增。
	rev2, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
		ID:            "alpha-proto",
		Source:        pluginruntime.OriginUploaded,
		FileName:      "alpha-v1-reupload.yingce-plugin",
		PackageSHA256: digestA,
		ManifestJSON:  `{"id":"alpha-proto","version":"1.0.0","enabled":true}`,
		HistoryJSON:   `[]`,
		InstalledAt:   installedAt,
		UpdatedAt:     updatedAt.Add(time.Second),
	}, blobA, rev1)
	if err != nil {
		t.Fatalf("UpsertEntryAndBlob duplicate sha256: %v", err)
	}
	if rev2 != 2 {
		t.Fatalf("second revision want 2, got %d", rev2)
	}

	// 4. 摘要与包体不匹配时必须拒绝写入。
	if _, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
		ID:            "bad-sha",
		Source:        pluginruntime.OriginUploaded,
		PackageSHA256: sha256Hex([]byte("other")),
		ManifestJSON:  `{"id":"bad-sha"}`,
	}, blobA, 0); err == nil {
		t.Fatal("mismatched sha256 and blob must be rejected")
	}

	// 5. 写入第二个条目并验证 ListEntries 排序、时间戳与最大 revision。
	blobB := []byte("zip-bytes-plugin-beta-v1")
	digestB := sha256Hex(blobB)
	rev3, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
		ID:            "beta-sms",
		Source:        pluginruntime.OriginUploaded,
		FileName:      "beta.yingce-plugin",
		PackageSHA256: digestB,
		ManifestJSON:  `{"id":"beta-sms","version":"1.0.0"}`,
		InstalledAt:   installedAt,
		UpdatedAt:     updatedAt,
	}, blobB, 0)
	if err != nil || rev3 != 3 {
		t.Fatalf("UpsertEntryAndBlob beta: rev=%d err=%v", rev3, err)
	}

	entries, maxRev, err = store.ListEntries(ctx)
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(entries) != 2 || maxRev != 3 {
		t.Fatalf("want 2 entries maxRev=3, got entries=%d maxRev=%d", len(entries), maxRev)
	}
	if entries[0].ID != "alpha-proto" || entries[1].ID != "beta-sms" {
		t.Fatalf("entries should be ordered by id ASC: %+v", entries)
	}
	if !entries[0].InstalledAt.Equal(installedAt) {
		t.Fatalf("InstalledAt nanosecond fidelity lost: want=%s got=%s", installedAt.Format(time.RFC3339Nano), entries[0].InstalledAt.Format(time.RFC3339Nano))
	}

	// 6. DeleteEntry 软撤回墓碑化 + 乐观锁 CAS：版本不匹配返回 409，匹配时墓碑化且删除最后一条记录后 maxRevision 严格递增不回退。
	if _, err := store.DeleteEntry(ctx, "beta-sms", entries[1].Revision-1); !errors.Is(err, pluginruntime.ErrRegistryRevisionConflict) {
		t.Fatalf("DeleteEntry stale expectedRevision must return ErrRegistryRevisionConflict, got %v", err)
	}
	rev4, err := store.DeleteEntry(ctx, "beta-sms", entries[1].Revision)
	if err != nil || rev4 != 4 {
		t.Fatalf("DeleteEntry beta: rev=%d err=%v", rev4, err)
	}
	// 重复按旧 revision 删除已删除条目必须 409；无条件恢复删除（-1）或期望已删除（0）幂等返回当前 maxRev。
	if _, err := store.DeleteEntry(ctx, "beta-sms", entries[1].Revision); !errors.Is(err, pluginruntime.ErrRegistryRevisionConflict) {
		t.Fatalf("DeleteEntry already deleted with positive rev must conflict, got %v", err)
	}
	rev4Dup, err := store.DeleteEntry(ctx, "beta-sms", -1)
	if err != nil || rev4Dup != 4 {
		t.Fatalf("DeleteEntry beta duplicate (-1): rev=%d err=%v", rev4Dup, err)
	}
	rev5, err := store.DeleteEntry(ctx, "alpha-proto", entries[0].Revision)
	if err != nil || rev5 != 5 {
		t.Fatalf("DeleteEntry alpha: rev=%d err=%v", rev5, err)
	}

	entries, maxRev, err = store.ListEntries(ctx)
	if err != nil {
		t.Fatalf("ListEntries after delete all: %v", err)
	}
	if len(entries) != 0 || maxRev != 5 {
		t.Fatalf("after deleting all active entries want len=0 maxRev=5, got len=%d maxRev=%d", len(entries), maxRev)
	}

	// 7. 已删除同 ID 重新安装时应正确覆盖墓碑行复活并继续递增 revision。
	rev6, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
		ID:            "alpha-proto",
		Source:        pluginruntime.OriginUploaded,
		FileName:      "alpha-v2.yingce-plugin",
		PackageSHA256: digestA,
		ManifestJSON:  `{"id":"alpha-proto","version":"2.0.0"}`,
	}, nil, 0)
	if err != nil || rev6 != 6 {
		t.Fatalf("re-upsert alpha after delete: rev=%d err=%v", rev6, err)
	}
	entries, maxRev, err = store.ListEntries(ctx)
	if err != nil || len(entries) != 1 || entries[0].ID != "alpha-proto" || entries[0].Withdrawn || maxRev != 6 {
		t.Fatalf("unexpected state after re-upsert: entries=%+v maxRev=%d err=%v", entries, maxRev, err)
	}
}

func TestPluginRegistryStoreConcurrentRevisionMonotonicity(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewPluginRegistryStore(db)
	ctx := context.Background()

	const workers = 6
	const opsPerWorker = 4
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		revs = make([]int64, 0, workers*opsPerWorker)
		errs = make([]error, 0)
	)
	sharedBlob := []byte("shared-concurrent-plugin-package")
	sharedDigest := sha256Hex(sharedBlob)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < opsPerWorker; i++ {
				id := fmt.Sprintf("concurrent-plugin-%d-%d", workerID, i)
				rev, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
					ID:            id,
					Source:        pluginruntime.OriginUploaded,
					FileName:      id + ".yingce-plugin",
					PackageSHA256: sharedDigest,
					ManifestJSON:  fmt.Sprintf(`{"id":%q,"version":"1.0.0"}`, id),
				}, sharedBlob, 0)
				mu.Lock()
				if err != nil {
					errs = append(errs, err)
				} else {
					revs = append(revs, rev)
				}
				mu.Unlock()
			}
		}(w)
	}
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("concurrent UpsertEntryAndBlob errors: %v", errs)
	}
	seen := make(map[int64]bool, len(revs))
	var highest int64
	for _, rev := range revs {
		if seen[rev] {
			t.Fatalf("duplicate revision detected under concurrency: %d (all=%v)", rev, revs)
		}
		seen[rev] = true
		if rev > highest {
			highest = rev
		}
	}
	if len(seen) != workers*opsPerWorker {
		t.Fatalf("want %d unique revisions, got %d", workers*opsPerWorker, len(seen))
	}
	entries, maxRev, err := store.ListEntries(ctx)
	if err != nil {
		t.Fatalf("ListEntries after concurrent writes: %v", err)
	}
	if len(entries) != workers*opsPerWorker || maxRev != highest {
		t.Fatalf("want entries=%d maxRev=%d, got entries=%d maxRev=%d", workers*opsPerWorker, highest, len(entries), maxRev)
	}
}

func TestPluginRegistryStoreOptimisticCASAndPruneOrphanBlobs(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewPluginRegistryStore(db)
	ctx := context.Background()

	blobV1 := []byte("cas-plugin-v1")
	digestV1 := sha256Hex(blobV1)
	blobV2A := []byte("cas-plugin-v2-a")
	digestV2A := sha256Hex(blobV2A)
	blobV2B := []byte("cas-plugin-v2-b")
	digestV2B := sha256Hex(blobV2B)

	rev1, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
		ID:            "cas-plugin",
		Source:        pluginruntime.OriginUploaded,
		FileName:      "v1.yingce-plugin",
		PackageSHA256: digestV1,
		ManifestJSON:  `{"id":"cas-plugin","version":"1.0.0"}`,
	}, blobV1, 0)
	if err != nil || rev1 != 1 {
		t.Fatalf("create v1: rev=%d err=%v", rev1, err)
	}

	// 同 expectedRevision=rev1 并发更新：恰有 1 个成功，1 个返回 409 Conflict（ErrRegistryRevisionConflict）。
	type outcome struct {
		rev int64
		err error
	}
	results := make([]outcome, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, spec := range []struct {
		ver    string
		blob   []byte
		digest string
	}{
		{"2.0.0-a", blobV2A, digestV2A},
		{"2.0.0-b", blobV2B, digestV2B},
	} {
		wg.Add(1)
		go func(idx int, ver string, blob []byte, digest string) {
			defer wg.Done()
			<-start
			rev, err := store.UpsertEntryAndBlob(ctx, pluginruntime.PersistedRegistryEntry{
				ID:            "cas-plugin",
				Source:        pluginruntime.OriginUploaded,
				FileName:      ver + ".yingce-plugin",
				PackageSHA256: digest,
				ManifestJSON:  fmt.Sprintf(`{"id":"cas-plugin","version":%q}`, ver),
			}, blob, rev1)
			results[idx] = outcome{rev: rev, err: err}
		}(i, spec.ver, spec.blob, spec.digest)
	}
	close(start)
	wg.Wait()

	var succeeded, conflicted int
	for _, r := range results {
		if r.err == nil {
			succeeded++
		} else {
			var appErr *kernel.AppError
			if !errors.As(r.err, &appErr) || appErr.Status != kernel.CodeConflict || !errors.Is(r.err, pluginruntime.ErrRegistryRevisionConflict) {
				t.Fatalf("expected 409 ErrRegistryRevisionConflict, got %v", r.err)
			}
			conflicted++
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("concurrent CAS on same expectedRevision: succeeded=%d conflicted=%d, want 1/1", succeeded, conflicted)
	}

	// PruneOrphanBlobs 应清理未被当前活跃记录或 History 引用的 v1 孤儿包体，保留胜出者包体。
	deleted, err := store.PruneOrphanBlobs(ctx)
	if err != nil {
		t.Fatalf("PruneOrphanBlobs: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("PruneOrphanBlobs deleted=%d, want 1 (stale v1)", deleted)
	}
	if _, err := store.GetBlob(ctx, digestV1); !errors.Is(err, pluginruntime.ErrBlobNotFound) {
		t.Fatalf("orphan v1 blob should be pruned, got err=%v", err)
	}
}
