package pluginruntime_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	adminrepository "mfncanvas/internal/modules/admin/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

func installTwoPhase(center *pluginruntime.Center, data []byte, fileName string) (pluginruntime.PluginView, error) {
	plan, _, err := center.StageInstall(data, fileName)
	if err != nil {
		return pluginruntime.PluginView{}, err
	}
	if !plan.Changed() {
		return plan.NoopView(), nil
	}
	view, _, err := center.CommitPlan(plan)
	if err != nil {
		center.DiscardStaged(plan)
		return pluginruntime.PluginView{}, err
	}
	center.CleanupCommittedPlan(plan)
	return view, nil
}

func setEnabledTwoPhase(center *pluginruntime.Center, id string, enabled bool) (pluginruntime.PluginView, error) {
	plan, _, err := center.StageSetEnabled(id, enabled)
	if err != nil {
		return pluginruntime.PluginView{}, err
	}
	if !plan.Changed() {
		return plan.NoopView(), nil
	}
	view, _, err := center.CommitPlan(plan)
	return view, err
}

func uninstallTwoPhase(center *pluginruntime.Center, id string) error {
	plan, _, err := center.StageUninstall(id)
	if err != nil {
		return err
	}
	if _, _, err := center.CommitPlan(plan); err != nil {
		return err
	}
	center.CleanupCommittedPlan(plan)
	return nil
}

func publishDeclarativeTwoPhase(center *pluginruntime.Center, id, expectedSHA256 string, prepare func(nextVersion string) ([]byte, error)) (pluginruntime.PluginView, error) {
	plan, _, err := center.StagePublishDeclarativeProtocol(id, expectedSHA256, prepare)
	if err != nil {
		return pluginruntime.PluginView{}, err
	}
	if !plan.Changed() {
		return plan.NoopView(), nil
	}
	view, _, err := center.CommitPlan(plan)
	if err != nil {
		center.DiscardStaged(plan)
		return pluginruntime.PluginView{}, err
	}
	center.CleanupCommittedPlan(plan)
	return view, nil
}

func findPluginView(center *pluginruntime.Center, id string) (pluginruntime.PluginView, bool) {
	for _, item := range center.List() {
		if item.Manifest.ID == id {
			return item, true
		}
	}
	return pluginruntime.PluginView{}, false
}

func buildZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeDeclarativeProtocolPkg(t *testing.T, id, version, path string) []byte {
	t.Helper()
	manifest := `{"apiVersion":"yingce.plugin/v2","id":"` + id + `","version":"` + version + `","name":"集群测试协议","author":"cluster-tester","runtime":{"backend":"declarative"},"contributes":{"providers":[{"id":"` + id + `","label":"集群测试文本","capabilities":["text"],"scopes":["admin.system-channel"],"create":{"method":"POST","path":"` + path + `"},"response":{}}]}}`
	return buildZipBytes(t, map[string]string{
		"manifest.json": manifest,
		"docs/note.txt": "protocol-" + version,
	})
}

func makeSMSPkg(t *testing.T, id, version string) []byte {
	t.Helper()
	manifest := `{"apiVersion":"yingce.plugin/v1","id":"` + id + `","version":"` + version + `","name":"集群测试短信","author":"cluster-tester","contributes":{"smsProviders":[{"id":"` + id + `-sms","label":"集群短信"}]}}`
	return buildZipBytes(t, map[string]string{"manifest.json": manifest})
}

type protocolSnapshotDigest struct {
	Providers map[string]string
	Releases  map[string][]string
}

func digestProtocolRegistry(reg *protocol.Registry) protocolSnapshotDigest {
	out := protocolSnapshotDigest{
		Providers: make(map[string]string),
		Releases:  make(map[string][]string),
	}
	if reg == nil {
		return out
	}
	for _, id := range reg.ReleaseProviderIDs() {
		if adapter, ok := reg.Resolve(id); ok && adapter != nil {
			meta := adapter.Metadata()
			out.Providers[id] = meta.Version + "|" + meta.Create + "|" + strings.Join([]string{meta.Name, meta.Vendor}, ":")
		}
		releases := reg.Releases(id)
		labels := make([]string, 0, len(releases))
		for _, r := range releases {
			flag := "0"
			if r.Current {
				flag = "1"
			}
			sel := "0"
			if r.Selectable {
				sel = "1"
			}
			labels = append(labels, r.Version+"@"+r.SHA256+"#c="+flag+",s="+sel)
		}
		sort.Strings(labels)
		out.Releases[id] = labels
	}
	return out
}

func waitCondition(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待条件超时（%s）: %s", timeout, desc)
}

func newTestRedisClient(t *testing.T, addr string) *redis.Client {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestClusterSyncCrossInstanceInstallPublishUpgradeUninstallAndRestore(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := adminrepository.NewPluginRegistryStore(db)
	mr := miniredis.RunT(t)
	redisA := newTestRedisClient(t, mr.Addr())
	redisB := newTestRedisClient(t, mr.Addr())

	dirA := t.TempDir()
	dirB := t.TempDir()

	centerA, err := pluginruntime.New(
		dirA,
		pluginruntime.WithRegistryStore(store),
		pluginruntime.WithRedisClient(redisA),
	)
	if err != nil {
		t.Fatalf("init centerA: %v", err)
	}
	// 实例 B 将保底周期设长，确保以下步骤是由 Redis PubSub 实时推送驱动收敛。
	centerB, err := pluginruntime.New(
		dirB,
		pluginruntime.WithRegistryStore(store),
		pluginruntime.WithRedisClient(redisB),
		pluginruntime.WithClusterSyncInterval(30*time.Second),
	)
	if err != nil {
		t.Fatalf("init centerB: %v", err)
	}

	listenerCtx, cancelListener := context.WithCancel(context.Background())
	listenerDone := make(chan error, 1)
	go func() {
		listenerDone <- centerB.RunClusterSyncListener(listenerCtx, redisB)
	}()
	t.Cleanup(func() {
		cancelListener()
		select {
		case err := <-listenerDone:
			if err != nil {
				t.Errorf("RunClusterSyncListener exited with error: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("RunClusterSyncListener did not exit cleanly after cancel")
		}
	})
	// 等待实例 B 完成 Redis 订阅。
	waitCondition(t, 2*time.Second, "miniredis subscriber registered", func() bool {
		ch := pluginruntime.ClusterReloadChannel()
		return mr.PubSubNumSub(ch)[ch] >= 1
	})

	const protoID = "cluster-decl-proto"

	// 1. 实例 A 发布声明式协议插件 v1 并启用 -> 实例 B 通过 Redis 通知实时加载并解包至各自独立目录。
	v1, err := publishDeclarativeTwoPhase(centerA, protoID, "", func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v1/cluster"), nil
	})
	if err != nil {
		t.Fatalf("centerA publish v1: %v", err)
	}
	if _, err := setEnabledTwoPhase(centerA, protoID, true); err != nil {
		t.Fatalf("centerA enable v1: %v", err)
	}
	waitCondition(t, 3*time.Second, "centerB synced v1", func() bool {
		if centerB.LocalRevision() < centerA.LocalRevision() {
			return false
		}
		adapter, ok := centerB.ProtocolRegistry().Resolve(protoID)
		return ok && adapter.Metadata().Create == "POST /v1/cluster"
	})
	if !reflect.DeepEqual(digestProtocolRegistry(centerA.ProtocolRegistry()), digestProtocolRegistry(centerB.ProtocolRegistry())) {
		t.Fatalf("v1 两实例 ProtocolRegistry 不一致:\nA=%+v\nB=%+v",
			digestProtocolRegistry(centerA.ProtocolRegistry()),
			digestProtocolRegistry(centerB.ProtocolRegistry()))
	}
	// 验证两实例各自本机独立目录中都完成了不可变内容寻址解包（<sha256>/.ready 与 manifest.json）。
	for name, center := range map[string]*pluginruntime.Center{"A": centerA, "B": centerB} {
		unpacked := center.UnpackedPackageDir(v1.SHA256)
		if unpacked == "" {
			t.Fatalf("instance %s UnpackedPackageDir empty for sha=%s", name, v1.SHA256)
		}
		if _, err := os.Stat(filepath.Join(unpacked, ".ready")); err != nil {
			t.Fatalf("instance %s missing .ready in %s: %v", name, unpacked, err)
		}
		if _, err := os.Stat(filepath.Join(unpacked, "manifest.json")); err != nil {
			t.Fatalf("instance %s missing manifest.json in %s: %v", name, unpacked, err)
		}
	}

	// 2. 实例 A 升级发布 v2 -> 实例 B 实时收敛至 v2，并完整拉齐 v2 + History[v1] 两个发行版。
	v2, err := publishDeclarativeTwoPhase(centerA, protoID, v1.SHA256, func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v2/cluster"), nil
	})
	if err != nil {
		t.Fatalf("centerA publish v2: %v", err)
	}
	waitCondition(t, 3*time.Second, "centerB synced v2", func() bool {
		if centerB.LocalRevision() < centerA.LocalRevision() {
			return false
		}
		adapter, ok := centerB.ProtocolRegistry().Resolve(protoID)
		return ok && adapter.Metadata().Create == "POST /v2/cluster" && len(centerB.ProtocolRegistry().Releases(protoID)) == 2
	})
	if !reflect.DeepEqual(digestProtocolRegistry(centerA.ProtocolRegistry()), digestProtocolRegistry(centerB.ProtocolRegistry())) {
		t.Fatalf("v2 两实例 ProtocolRegistry 不一致:\nA=%+v\nB=%+v",
			digestProtocolRegistry(centerA.ProtocolRegistry()),
			digestProtocolRegistry(centerB.ProtocolRegistry()))
	}
	if _, err := os.Stat(filepath.Join(centerB.UnpackedPackageDir(v2.SHA256), ".ready")); err != nil {
		t.Fatalf("centerB missing v2 unpacked dir: %v", err)
	}

	// 3. 实例 A 卸载协议插件（Withdrawn=true）后，再 RestoreRecord 无损复活 -> 实例 B 全程实时同步。
	uninstallPlan, _, err := centerA.StageUninstall(protoID)
	if err != nil {
		t.Fatalf("centerA StageUninstall: %v", err)
	}
	_, prevBeforeUninstall, err := centerA.CommitPlan(uninstallPlan)
	if err != nil {
		t.Fatalf("centerA CommitPlan uninstall: %v", err)
	}
	waitCondition(t, 3*time.Second, "centerB synced protocol withdrawal", func() bool {
		if centerB.LocalRevision() < centerA.LocalRevision() {
			return false
		}
		_, ok := centerB.ProtocolRegistry().Resolve(protoID)
		return !ok
	})
	if err := centerA.RestoreRecord(protoID, prevBeforeUninstall); err != nil {
		t.Fatalf("centerA RestoreRecord: %v", err)
	}
	waitCondition(t, 3*time.Second, "centerB synced restore", func() bool {
		if centerB.LocalRevision() < centerA.LocalRevision() {
			return false
		}
		adapter, ok := centerB.ProtocolRegistry().Resolve(protoID)
		return ok && adapter.Metadata().Create == "POST /v2/cluster" && len(centerB.ProtocolRegistry().Releases(protoID)) == 2
	})
	if !reflect.DeepEqual(digestProtocolRegistry(centerA.ProtocolRegistry()), digestProtocolRegistry(centerB.ProtocolRegistry())) {
		t.Fatalf("RestoreRecord 后两实例 ProtocolRegistry 不一致")
	}

	// 4. 实例 A 安装并彻底卸载非协议插件（SMS，触发 DeleteEntry 墓碑递增 revision）-> 实例 B 实时同步新增与删除。
	const smsID = "cluster-ephemeral-sms"
	if _, err := installTwoPhase(centerA, makeSMSPkg(t, smsID, "1.0.0"), smsID+".yingce-plugin"); err != nil {
		t.Fatalf("centerA install sms: %v", err)
	}
	hasPlugin := func(center *pluginruntime.Center, id string) (pluginruntime.PluginView, bool) {
		for _, item := range center.List() {
			if item.Manifest.ID == id {
				return item, true
			}
		}
		return pluginruntime.PluginView{}, false
	}
	waitCondition(t, 3*time.Second, "centerB synced sms install", func() bool {
		_, ok := hasPlugin(centerB, smsID)
		return ok
	})
	if err := uninstallTwoPhase(centerA, smsID); err != nil {
		t.Fatalf("centerA uninstall sms: %v", err)
	}
	waitCondition(t, 3*time.Second, "centerB synced sms delete", func() bool {
		if centerB.LocalRevision() < centerA.LocalRevision() {
			return false
		}
		_, ok := hasPlugin(centerB, smsID)
		return !ok
	})

	// 5. 实例 A 切换内置工作流插件启停态 -> 实例 B 实时同步启停态。
	const builtInWorkflow = "runninghub-workflow-provider"
	if _, err := setEnabledTwoPhase(centerA, builtInWorkflow, false); err != nil {
		t.Fatalf("centerA disable built-in workflow: %v", err)
	}
	waitCondition(t, 3*time.Second, "centerB synced built-in disabled", func() bool {
		view, ok := hasPlugin(centerB, builtInWorkflow)
		return ok && view.Status == "disabled"
	})
	if _, err := setEnabledTwoPhase(centerA, builtInWorkflow, true); err != nil {
		t.Fatalf("centerA enable built-in workflow: %v", err)
	}
	waitCondition(t, 3*time.Second, "centerB synced built-in enabled", func() bool {
		view, ok := hasPlugin(centerB, builtInWorkflow)
		return ok && view.Status == "enabled"
	})
}

func TestClusterSyncPeriodicReconcileRecoversDroppedBroadcast(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := adminrepository.NewPluginRegistryStore(db)
	mr := miniredis.RunT(t)
	redisB := newTestRedisClient(t, mr.Addr())

	// 实例 A 故意不配置 Redis 客户端/广播器，模拟 Redis 通知丢失场景。
	centerA, err := pluginruntime.New(t.TempDir(), pluginruntime.WithRegistryStore(store))
	if err != nil {
		t.Fatalf("init centerA: %v", err)
	}
	// 实例 B 配置较短保底对账周期（100ms），验证丢消息后靠周期对账自动收敛防脑裂。
	centerB, err := pluginruntime.New(
		t.TempDir(),
		pluginruntime.WithRegistryStore(store),
		pluginruntime.WithRedisClient(redisB),
		pluginruntime.WithClusterSyncInterval(100*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("init centerB: %v", err)
	}
	// 实例 C 不传入 Redis 客户端（纯保底对账模式）。
	centerC, err := pluginruntime.New(
		t.TempDir(),
		pluginruntime.WithRegistryStore(store),
		pluginruntime.WithClusterSyncInterval(100*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("init centerC: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = centerB.RunClusterSyncListener(ctx, redisB)
	}()
	go func() {
		defer wg.Done()
		_ = centerC.RunClusterSyncListener(ctx, nil)
	}()
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})

	const protoID = "reconcile-only-proto"
	if _, err := publishDeclarativeTwoPhase(centerA, protoID, "", func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v1/reconcile"), nil
	}); err != nil {
		t.Fatalf("centerA publish: %v", err)
	}
	if _, err := setEnabledTwoPhase(centerA, protoID, true); err != nil {
		t.Fatalf("centerA enable: %v", err)
	}

	waitCondition(t, 3*time.Second, "centerB & centerC reconciled via periodic ticker", func() bool {
		aB, okB := centerB.ProtocolRegistry().Resolve(protoID)
		aC, okC := centerC.ProtocolRegistry().Resolve(protoID)
		return okB && aB.Metadata().Create == "POST /v1/reconcile" &&
			okC && aC.Metadata().Create == "POST /v1/reconcile" &&
			centerB.LocalRevision() == centerA.LocalRevision() &&
			centerC.LocalRevision() == centerA.LocalRevision()
	})

	if !reflect.DeepEqual(digestProtocolRegistry(centerA.ProtocolRegistry()), digestProtocolRegistry(centerB.ProtocolRegistry())) {
		t.Fatalf("保底对账后实例 A 与实例 B 协议快照不一致")
	}
	if !reflect.DeepEqual(digestProtocolRegistry(centerA.ProtocolRegistry()), digestProtocolRegistry(centerC.ProtocolRegistry())) {
		t.Fatalf("纯保底对账后实例 A 与实例 C 协议快照不一致")
	}
}

func TestClusterSyncCustomBroadcasterOption(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := adminrepository.NewPluginRegistryStore(db)

	var (
		mu       sync.Mutex
		revs     []int64
		failNext bool
	)
	center, err := pluginruntime.New(
		t.TempDir(),
		pluginruntime.WithRegistryStore(store),
		pluginruntime.WithRedisBroadcaster(func(_ context.Context, rev int64) error {
			mu.Lock()
			defer mu.Unlock()
			revs = append(revs, rev)
			if failNext {
				return errors.New("simulated broadcast error")
			}
			return nil
		}),
	)
	if err != nil {
		t.Fatalf("init center: %v", err)
	}

	// 广播成功时应按顺序收到 revision。
	if _, err := installTwoPhase(center, makeSMSPkg(t, "cb-sms", "1.0.0"), "cb-sms.yingce-plugin"); err != nil {
		t.Fatalf("install: %v", err)
	}
	// 广播失败不应回滚已持久化至 PG 的状态。
	mu.Lock()
	failNext = true
	mu.Unlock()
	if _, err := setEnabledTwoPhase(center, "cb-sms", true); err != nil {
		t.Fatalf("broadcast failure must not fail committed SetEnabled: %v", err)
	}

	mu.Lock()
	gotRevs := append([]int64(nil), revs...)
	mu.Unlock()
	if len(gotRevs) != 2 || gotRevs[0] <= 0 || gotRevs[1] <= gotRevs[0] {
		t.Fatalf("broadcaster revisions expected 2 strictly increasing values, got %v", gotRevs)
	}
}

func TestImmutableUnpackedDirectoryNeverRemovedDuringConcurrentReload(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := adminrepository.NewPluginRegistryStore(db)
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithRegistryStore(store))
	if err != nil {
		t.Fatalf("init center: %v", err)
	}

	const protoID = "immutable-unpack-proto"
	v1, err := publishDeclarativeTwoPhase(center, protoID, "", func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v1/immutable"), nil
	})
	if err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if _, err := setEnabledTwoPhase(center, protoID, true); err != nil {
		t.Fatalf("enable v1: %v", err)
	}

	dirV1 := center.UnpackedPackageDir(v1.SHA256)
	manifestV1 := filepath.Join(dirV1, "manifest.json")
	readyV1 := filepath.Join(dirV1, ".ready")
	noteV1 := filepath.Join(dirV1, "docs", "note.txt")

	dirStatBefore, err := os.Stat(dirV1)
	if err != nil {
		t.Fatalf("stat unpacked v1 dir: %v", err)
	}
	manifestStatBefore, err := os.Stat(manifestV1)
	if err != nil {
		t.Fatalf("stat unpacked v1 manifest: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var (
		wg        sync.WaitGroup
		readErrs  atomic.Int64
		reloads   atomic.Int64
		reloadErr atomic.Value
	)

	// 6 个并发读协程持续读取正在使用的 <sha256> 解包目录中的文件。
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				if _, err := os.ReadFile(manifestV1); err != nil {
					readErrs.Add(1)
				}
				if _, err := os.ReadFile(readyV1); err != nil {
					readErrs.Add(1)
				}
				if data, err := os.ReadFile(noteV1); err != nil || string(data) != "protocol-1.0.0" {
					readErrs.Add(1)
				}
			}
		}()
	}

	// 3 个并发重载协程反复调用 ReloadFromStore。
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 12; j++ {
				if err := center.ReloadFromStore(context.Background()); err != nil {
					reloadErr.Store(err)
					return
				}
				reloads.Add(1)
			}
		}()
	}

	// 并发重载进行期间将插件升级到 v2。
	v2, err := publishDeclarativeTwoPhase(center, protoID, v1.SHA256, func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v2/immutable"), nil
	})
	if err != nil {
		cancel()
		wg.Wait()
		t.Fatalf("publish v2 during concurrent reload: %v", err)
	}

	// 等待所有重载协程完成后再停止读协程。
	waitCondition(t, 5*time.Second, "concurrent reloads finished", func() bool {
		return reloads.Load() >= 36 || reloadErr.Load() != nil
	})
	cancel()
	wg.Wait()

	if v := reloadErr.Load(); v != nil {
		t.Fatalf("concurrent ReloadFromStore error: %v", v)
	}
	if readErrs.Load() != 0 {
		t.Fatalf("并发重载期间读取在用不可变目录出现 %d 次错误", readErrs.Load())
	}

	// 验证原 v1 解包目录与文件 inode 完全未被删除或替换。
	dirStatAfter, err := os.Stat(dirV1)
	if err != nil {
		t.Fatalf("v1 unpacked dir removed unexpectedly: %v", err)
	}
	manifestStatAfter, err := os.Stat(manifestV1)
	if err != nil {
		t.Fatalf("v1 unpacked manifest removed unexpectedly: %v", err)
	}
	if !os.SameFile(dirStatBefore, dirStatAfter) {
		t.Fatal("已有在用 <sha256> 解包目录被删除重建（os.SameFile=false）")
	}
	if !os.SameFile(manifestStatBefore, manifestStatAfter) {
		t.Fatal("已有在用 <sha256>/manifest.json 被覆写或删除重建（os.SameFile=false）")
	}

	// 验证 v2 原子解包在独立的新 <sha256_v2> 目录中。
	dirV2 := center.UnpackedPackageDir(v2.SHA256)
	if dirV2 == "" || dirV2 == dirV1 {
		t.Fatalf("v2 unpacked dir invalid: dirV1=%s dirV2=%s", dirV1, dirV2)
	}
	if raw, err := os.ReadFile(filepath.Join(dirV2, "docs", "note.txt")); err != nil || string(raw) != "protocol-2.0.0" {
		t.Fatalf("v2 unpacked file mismatch: raw=%q err=%v", string(raw), err)
	}
}

// TestMultiInstanceConcurrentPublishCASRejectsStaleRevision 对抗测试：
// 实例 A 与实例 B 共享真实 PostgreSQL PluginRegistryStore，基于同一 expectedRevision 同时 Stage 发布新版本，
// 随后并发 CommitPlan：先到实例成功落库并保留发行版，后到实例返回 409 Conflict，绝不发生 Lost Update。
func TestMultiInstanceConcurrentPublishCASRejectsStaleRevision(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := adminrepository.NewPluginRegistryStore(db)

	centerA, err := pluginruntime.New(t.TempDir(), pluginruntime.WithRegistryStore(store))
	if err != nil {
		t.Fatalf("init centerA: %v", err)
	}
	centerB, err := pluginruntime.New(t.TempDir(), pluginruntime.WithRegistryStore(store))
	if err != nil {
		t.Fatalf("init centerB: %v", err)
	}

	const protoID = "cas-race-proto"
	v1, err := publishDeclarativeTwoPhase(centerA, protoID, "", func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v1/cas"), nil
	})
	if err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if _, err := setEnabledTwoPhase(centerA, protoID, true); err != nil {
		t.Fatalf("enable v1: %v", err)
	}
	if err := centerB.ReloadFromStore(context.Background()); err != nil {
		t.Fatalf("centerB sync v1: %v", err)
	}

	// 实例 A 与实例 B 基于同一 v1 revision 各自完成 StagePublishDeclarativeProtocol。
	planA, _, err := centerA.StagePublishDeclarativeProtocol(protoID, v1.SHA256, func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v2/from-instance-A"), nil
	})
	if err != nil {
		t.Fatalf("centerA stage v2: %v", err)
	}
	planB, _, err := centerB.StagePublishDeclarativeProtocol(protoID, v1.SHA256, func(nextVersion string) ([]byte, error) {
		return makeDeclarativeProtocolPkg(t, protoID, nextVersion, "/v2/from-instance-B"), nil
	})
	if err != nil {
		t.Fatalf("centerB stage v2: %v", err)
	}

	type commitResult struct {
		who  string
		view pluginruntime.PluginView
		err  error
	}
	resCh := make(chan commitResult, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		view, _, err := centerA.CommitPlan(planA)
		resCh <- commitResult{who: "A", view: view, err: err}
	}()
	go func() {
		defer wg.Done()
		<-start
		view, _, err := centerB.CommitPlan(planB)
		resCh <- commitResult{who: "B", view: view, err: err}
	}()
	close(start)
	wg.Wait()
	close(resCh)

	var winner commitResult
	var conflicts int
	for res := range resCh {
		if res.err == nil {
			winner = res
		} else {
			var appErr *kernel.AppError
			if !errors.As(res.err, &appErr) || appErr.Status != kernel.CodeConflict {
				t.Fatalf("loser %s expected 409 Conflict, got: %v", res.who, res.err)
			}
			conflicts++
		}
	}
	if winner.who == "" || conflicts != 1 {
		t.Fatalf("expected exactly 1 winner and 1 conflict, got winner=%q conflicts=%d", winner.who, conflicts)
	}

	// 两个实例重新对账后，必须一致呈现胜出者发行版 + v1 历史发行版，绝不丢失发行版。
	if err := centerA.ReloadFromStore(context.Background()); err != nil {
		t.Fatalf("centerA reload: %v", err)
	}
	if err := centerB.ReloadFromStore(context.Background()); err != nil {
		t.Fatalf("centerB reload: %v", err)
	}
	viewA, okA := findPluginView(centerA, protoID)
	viewB, okB := findPluginView(centerB, protoID)
	if !okA || !okB || viewA.SHA256 != winner.view.SHA256 || viewB.SHA256 != winner.view.SHA256 {
		t.Fatalf("winner release lost or diverged: winner=%s viewA=%s viewB=%s", winner.view.SHA256, viewA.SHA256, viewB.SHA256)
	}
	if got := len(centerA.ProtocolRegistry().Releases(protoID)); got != 2 {
		t.Fatalf("expected 2 releases (v1 history + v2 winner), got %d", got)
	}
}

// TestUnpackedDirectoryAndOrphanBlobGC 对抗测试：
// 安装 SMS 插件 v1 -> 升级到 v2 -> 卸载后，验证：
//  1. 过期不再被引用的 unpacked/<sha256>/ 本地目录被 GC 回收；
//  2. PG plugin_package_blobs 中无引用的孤儿行被自动回收；
//  3. 仍被引用的活跃/历史发行版解包目录与 Blob 完好无损。
func TestUnpackedDirectoryAndOrphanBlobGC(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := adminrepository.NewPluginRegistryStore(db)

	center, err := pluginruntime.New(
		t.TempDir(),
		pluginruntime.WithRegistryStore(store),
		pluginruntime.WithUnpackedGCGracePeriod(0),
	)
	if err != nil {
		t.Fatalf("init center: %v", err)
	}

	const smsID = "gc-test-sms"
	v1, err := installTwoPhase(center, makeSMSPkg(t, smsID, "1.0.0"), smsID+"-v1.yingce-plugin")
	if err != nil {
		t.Fatalf("install v1: %v", err)
	}
	dirV1 := center.UnpackedPackageDir(v1.SHA256)
	if _, err := os.Stat(dirV1); err != nil {
		t.Fatalf("expected v1 unpacked dir %s: %v", dirV1, err)
	}
	if _, err := store.GetBlob(context.Background(), v1.SHA256); err != nil {
		t.Fatalf("expected v1 blob in PG: %v", err)
	}

	// 升级 SMS 到 v2（SMS 无 History 保留）：v1 的 unpacked 目录与 PG 孤儿 Blob 均应被回收，v2 保留。
	v2, err := installTwoPhase(center, makeSMSPkg(t, smsID, "2.0.0"), smsID+"-v2.yingce-plugin")
	if err != nil {
		t.Fatalf("install v2: %v", err)
	}
	dirV2 := center.UnpackedPackageDir(v2.SHA256)
	if _, err := os.Stat(dirV2); err != nil {
		t.Fatalf("expected v2 unpacked dir %s: %v", dirV2, err)
	}
	if _, err := os.Stat(dirV1); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale v1 unpacked dir %s should be GC'd, stat err=%v", dirV1, err)
	}
	if _, err := store.GetBlob(context.Background(), v1.SHA256); !errors.Is(err, pluginruntime.ErrBlobNotFound) {
		t.Fatalf("orphan v1 blob should be pruned from PG, got err=%v", err)
	}
	if _, err := store.GetBlob(context.Background(), v2.SHA256); err != nil {
		t.Fatalf("active v2 blob must remain in PG: %v", err)
	}

	// 卸载 SMS：v2 的 unpacked 目录与 PG 孤儿 Blob 也应被回收。
	if err := uninstallTwoPhase(center, smsID); err != nil {
		t.Fatalf("uninstall sms: %v", err)
	}
	if _, err := os.Stat(dirV2); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("uninstalled v2 unpacked dir %s should be GC'd, stat err=%v", dirV2, err)
	}
	if _, err := store.GetBlob(context.Background(), v2.SHA256); !errors.Is(err, pluginruntime.ErrBlobNotFound) {
		t.Fatalf("orphan v2 blob should be pruned after uninstall, got err=%v", err)
	}
}
