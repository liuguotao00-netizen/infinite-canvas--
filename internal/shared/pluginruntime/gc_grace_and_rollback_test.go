package pluginruntime

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func buildTestPluginZip(t *testing.T, id, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	manifest := `{"apiVersion":"yingce.plugin/v2","id":"` + id + `","version":"` + version + `","name":"` + id + `","author":"tester","runtime":{"backend":"declarative"},"contributes":{"providers":[{"id":"` + id + `","label":"Test","capabilities":["text"],"scopes":["admin.system-channel"],"create":{"method":"POST","path":"/v1/chat/completions"},"response":{}}]}}`
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatalf("create manifest entry: %v", err)
	}
	if _, err := w.Write([]byte(manifest)); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func buildTestDeletablePluginZip(t *testing.T, id, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	manifest := `{"apiVersion":"yingce.plugin/v1","id":"` + id + `","version":"` + version + `","name":"` + id + `","author":"tester","contributes":{"smsProviders":[{"id":"` + id + `-sms","label":"Test SMS"}]}}`
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatalf("create manifest entry: %v", err)
	}
	if _, err := w.Write([]byte(manifest)); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

// TestUnpackedGCGracePeriodStartsAtUnreferencedMoment 验证 H-C3：
// 已运行超过 30s 的插件热切卸载/升级脱离活跃快照时，宽限期从脱离时刻（unreferencedAt）起算，
// 绝不在热切瞬间 0ms 误删仍在被并发读路径使用的旧解包目录；超过宽限期后再安全回收。
func TestUnpackedGCGracePeriodStartsAtUnreferencedMoment(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	center, err := New(dir, WithUnpackedGCGracePeriod(30*time.Second))
	if err != nil {
		t.Fatalf("new center: %v", err)
	}
	center.nowFn = func() time.Time { return now }

	pkgV1 := buildTestPluginZip(t, "gc-grace-plugin", "1.0.0")
	digestV1 := pluginHash(pkgV1)
	planInstall, _, err := center.StageInstall(pkgV1, "v1.yingce-plugin")
	if err != nil {
		t.Fatalf("stage install: %v", err)
	}
	if _, _, err := center.CommitPlan(planInstall); err != nil {
		t.Fatalf("commit install: %v", err)
	}
	center.CleanupCommittedPlan(planInstall)

	unpackedV1 := filepath.Join(center.unpackedDir, digestV1)
	if _, err := os.Stat(unpackedV1); err != nil {
		t.Fatalf("expected unpacked dir v1 to exist: %v", err)
	}

	// 模拟插件已稳定运行 2 小时（远超 30s 宽限期），此时热切卸载。
	now = now.Add(2 * time.Hour)
	planUninstall, _, err := center.StageUninstall("gc-grace-plugin")
	if err != nil {
		t.Fatalf("stage uninstall: %v", err)
	}
	if _, _, err := center.CommitPlan(planUninstall); err != nil {
		t.Fatalf("commit uninstall: %v", err)
	}

	// 热切瞬间（0s）：宽限期刚从此刻起算，旧解包目录必须完好保留。
	if _, err := os.Stat(unpackedV1); err != nil {
		t.Fatalf("unpacked dir v1 must NOT be deleted immediately on hot-swap: %v", err)
	}

	// 推进 29s（仍在宽限期内）再触发一次 reload：目录仍必须保留。
	now = now.Add(29 * time.Second)
	if err := center.reload(); err != nil {
		t.Fatalf("reload within grace period: %v", err)
	}
	if _, err := os.Stat(unpackedV1); err != nil {
		t.Fatalf("unpacked dir v1 must still exist at 29s (<30s grace): %v", err)
	}

	// 再推进 2s（累计 31s >= 30s 宽限期）触发 reload：目录应被安全回收。
	now = now.Add(2 * time.Second)
	if err := center.reload(); err != nil {
		t.Fatalf("reload after grace period: %v", err)
	}
	if _, err := os.Stat(unpackedV1); !os.IsNotExist(err) {
		t.Fatalf("unpacked dir v1 should be removed after 30s grace, stat err=%v", err)
	}
}

// TestCommitPlanDefersPruneOrphanBlobsAndDeleteEntryCAS 验证 H-C4：
// 1) DeleteEntry 乐观锁版本不匹配返回 409（ErrRegistryRevisionConflict）；
// 2) CommitPlan 阶段 2 不提前 PruneOrphanBlobs，当阶段 3 PG 事务失败执行 RestoreRecord 时原版本 Blob 100% 仍在；
// 3) 仅阶段 3 成功调用 CleanupCommittedPlan 后才清理孤儿 Blob。
func TestCommitPlanDefersPruneOrphanBlobsAndDeleteEntryCAS(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryRegistryStore()
	center, err := New(t.TempDir(), WithRegistryStore(store), WithUnpackedGCGracePeriod(0))
	if err != nil {
		t.Fatalf("new center: %v", err)
	}

	pkgV1 := buildTestDeletablePluginZip(t, "rollback-blob-plugin", "1.0.0")
	digestV1 := pluginHash(pkgV1)
	planV1, _, err := center.StageInstall(pkgV1, "v1.yingce-plugin")
	if err != nil {
		t.Fatalf("stage v1: %v", err)
	}
	if _, _, err := center.CommitPlan(planV1); err != nil {
		t.Fatalf("commit v1: %v", err)
	}
	center.CleanupCommittedPlan(planV1)

	// 验证 DeleteEntry 乐观锁 CAS：陈旧版本必须返回 ErrRegistryRevisionConflict。
	entries, _, err := store.ListEntries(ctx)
	if err != nil || len(entries) == 0 {
		t.Fatalf("list entries: %+v err=%v", entries, err)
	}
	var currentRev int64
	for _, entry := range entries {
		if entry.ID == "rollback-blob-plugin" {
			currentRev = entry.Revision
		}
	}
	if _, err := store.DeleteEntry(ctx, "rollback-blob-plugin", currentRev+99); !errors.Is(err, ErrRegistryRevisionConflict) {
		t.Fatalf("DeleteEntry with stale revision must return ErrRegistryRevisionConflict, got %v", err)
	}

	// 模拟卸载阶段 1+2 提交，但阶段 3 外部 PG 事务失败：此时 v1 Blob 必须仍在 store 中，
	// 以便 RestoreRecord 无损恢复并让其他实例能拉取到 v1 Blob。
	planUninstall, _, err := center.StageUninstall("rollback-blob-plugin")
	if err != nil {
		t.Fatalf("stage uninstall: %v", err)
	}
	_, previous, err := center.CommitPlan(planUninstall)
	if err != nil {
		t.Fatalf("commit uninstall: %v", err)
	}
	if _, err := store.GetBlob(ctx, digestV1); err != nil {
		t.Fatalf("v1 blob must survive CommitPlan before CleanupCommittedPlan so RestoreRecord is lossless: %v", err)
	}
	// 阶段 3 失败触发 RestoreRecord：恢复后插件与 Blob 均完好无损。
	if err := center.RestoreRecord("rollback-blob-plugin", previous); err != nil {
		t.Fatalf("restore record: %v", err)
	}
	if _, err := store.GetBlob(ctx, digestV1); err != nil {
		t.Fatalf("v1 blob must exist after RestoreRecord: %v", err)
	}

	// 再次完整卸载并执行阶段 3 成功后的 CleanupCommittedPlan：此时孤儿 v1 Blob 应被清理。
	planUninstall2, _, err := center.StageUninstall("rollback-blob-plugin")
	if err != nil {
		t.Fatalf("stage uninstall 2: %v", err)
	}
	if _, _, err := center.CommitPlan(planUninstall2); err != nil {
		t.Fatalf("commit uninstall 2: %v", err)
	}
	center.CleanupCommittedPlan(planUninstall2)
	if _, err := store.GetBlob(ctx, digestV1); !errors.Is(err, ErrBlobNotFound) {
		t.Fatalf("v1 orphan blob should be pruned after CleanupCommittedPlan, got err=%v", err)
	}
}
