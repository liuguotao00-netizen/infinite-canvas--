package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	canvasapp "mfncanvas/internal/modules/canvas/application"
	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/taskstate"
)

func withRetentionTempDataDir(t *testing.T) {
	t.Helper()
	previous := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() { config.Cfg.DataDir = previous })
}

func seedRetentionResource(t *testing.T, store *gorm.DB, userID, id string) storagedto.Resource {
	t.Helper()
	objectKey := "users/" + userID + "/image/" + id + ".png"
	if err := storagesvc.PutLocalObject(objectKey, []byte("data")); err != nil {
		t.Fatalf("seed object %s: %v", id, err)
	}
	now := time.Now().UTC()
	resource := storagedto.Resource{
		ID: id, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", MimeType: "image/png", Size: 4, ObjectKey: objectKey,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := storagerepository.NewStore(store).CreateResource(&resource); err != nil {
		t.Fatalf("seed resource %s: %v", id, err)
	}
	return resource
}

func createRetentionCanvasWithNode(t *testing.T, projects canvasapp.CanvasProjects, ctx context.Context, canvasID, nodeID, docResourceID string) {
	t.Helper()
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "create-" + canvasID,
		Operations: []document.Operation{{Type: "create_canvas", ID: canvasID, Patch: map[string]json.RawMessage{"title": json.RawMessage(`"硬删测试"`)}}},
	}); err != nil {
		t.Fatalf("create canvas %s: %v", canvasID, err)
	}
	metadata := map[string]any{"content": "https://cdn.example/" + nodeID + ".png"}
	if docResourceID != "" {
		metadata["extra"] = map[string]any{"url": "resource:" + docResourceID}
	}
	node, _ := json.Marshal(map[string]any{"id": nodeID, "type": "image", "title": "节点", "metadata": metadata})
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "node-" + nodeID, BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: node}},
	}); err != nil {
		t.Fatalf("create node %s: %v", canvasID, err)
	}
}

func waitRetentionCondition(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(message)
}

func runResourceDeletionWorkerBriefly(t *testing.T, svc storagesvc.Service, done func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- svc.RunResourceDeletionWorker(ctx) }()
	waitRetentionCondition(t, 5*time.Second, done, "resource deletion worker did not finish expected jobs")
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("resource deletion worker: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("resource deletion worker did not stop")
	}
}

// TestCanvasHardDeleteImmediatelyReleasesQuotaWithRealStorage 验证删除画布立即物理硬删、
// 秒级释放独占无引用资源与存储配额、保留仍被其他画布/素材/任务引用的共享资源，
// 并在最后一个引用画布硬删后释放共享资源由 deletion worker 事务外物理删除本地对象。
func TestCanvasHardDeleteImmediatelyReleasesQuotaWithRealStorage(t *testing.T) {
	withRetentionTempDataDir(t)
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(env)
	const userID = "user-hard-delete-integration"
	ctx := canvasTestContext(userID)

	for _, id := range []string{"res-release-main", "res-release-cand", "res-doc", "res-shared", "res-external"} {
		seedRetentionResource(t, store, userID, id)
	}
	createRetentionCanvasWithNode(t, projects, ctx, "canvas-hd-A", "node-A", "res-doc")
	createRetentionCanvasWithNode(t, projects, ctx, "canvas-hd-B", "node-B", "")
	if _, err := projects.CreateCanvasMediaVersion(ctx, "canvas-hd-A", canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-hd-A1", NodeID: "node-A", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media:         json.RawMessage(`{"storageKey":"resource:res-release-main","content":"/api/resources/res-release-main/file"}`),
		Candidates:    json.RawMessage(`[{"outputIndex":0,"media":{"storageKey":"resource:res-release-cand"}}]`),
		Generation:    json.RawMessage(`{"references":["resource:res-shared"]}`),
		Receipt:       json.RawMessage(`{"resourceId":"res-external"}`),
		InputSnapshot: json.RawMessage(`{"references":["resource:res-shared"]}`),
		DedupKey:      "ver-hd-A1",
	}); err != nil {
		t.Fatalf("create version A: %v", err)
	}
	if _, err := projects.CreateCanvasMediaVersion(ctx, "canvas-hd-B", canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-hd-B1", NodeID: "node-B", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media:    json.RawMessage(`{"storageKey":"resource:res-shared","content":"/api/resources/res-shared/file"}`),
		DedupKey: "ver-hd-B1",
	}); err != nil {
		t.Fatalf("create version B: %v", err)
	}
	assetTime := time.Now().UTC().Format(time.RFC3339Nano)
	if err := usersrepository.NewStore(store).SaveAssetRow(&usersdto.Asset{
		ID: "asset-hd-external", UserID: userID, Kind: "image", Title: "保留引用素材", Status: usersdto.AssetStatusConfirmed,
		Payload: `{"storageKey":"resource:res-external"}`, CreatedAt: assetTime, UpdatedAt: assetTime,
	}); err != nil {
		t.Fatalf("seed asset reference: %v", err)
	}
	task := generationdto.Task{
		ID: "task-hd-external", UserID: userID, IdempotencyKey: "idem-hd-external", RequestHash: "hash",
		ExecutionKind: generationdto.ExecutionKindStandard, Status: taskstate.TaskStatusSucceeded,
		InputJSON: `{"references":["resource:res-external"]}`, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatalf("seed task reference: %v", err)
	}

	usageBefore, err := env.storage.CachedAccountFileStorageUsage(userID)
	if err != nil || usageBefore.UsedBytes != 20 {
		t.Fatalf("usage before hard delete = %+v err=%v", usageBefore, err)
	}

	// 删除画布 A：立即物理删除画布、版本、计数器，立即释放独占的 3 个资源并失效配额缓存。
	if err := projects.DeleteCurrentUserCanvasProject(ctx, "canvas-hd-A"); err != nil {
		t.Fatalf("delete canvas A: %v", err)
	}
	// 重复删除幂等成功。
	if err := projects.DeleteCurrentUserCanvasProject(ctx, "canvas-hd-A"); err != nil {
		t.Fatalf("repeat delete canvas A: %v", err)
	}
	repo := canvasrepo.NewStore(store)
	if _, found, _ := repo.FindUserCanvasProject(userID, "canvas-hd-A"); found {
		t.Fatal("canvas A row must be physically deleted immediately")
	}
	var counterCount int64
	if err := store.Model(&canvasmodel.CanvasMediaVersionCounter{}).Where("owner_key = ? AND canvas_id = ?", userID, "canvas-hd-A").Count(&counterCount).Error; err != nil || counterCount != 0 {
		t.Fatalf("canvas A counters must be deleted immediately: count=%d err=%v", counterCount, err)
	}
	for _, id := range []string{"res-release-main", "res-release-cand", "res-doc"} {
		if _, err := storagerepository.NewStore(store).GetResource(id); err == nil {
			t.Fatalf("unreferenced resource %s must be soft-deleted immediately", id)
		}
	}
	for _, id := range []string{"res-shared", "res-external"} {
		if _, err := storagerepository.NewStore(store).GetResource(id); err != nil {
			t.Fatalf("still-referenced resource %s must remain ready: %v", id, err)
		}
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("resource_id IN ?", []string{"res-release-main", "res-release-cand", "res-doc", "res-shared", "res-external"}).Find(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("expected exactly 3 outbox jobs for unreferenced originals, got %+v", jobs)
	}
	usageAfter, err := env.storage.CachedAccountFileStorageUsage(userID)
	if err != nil || usageAfter.UsedBytes != 8 {
		t.Fatalf("usage immediately after A hard delete = %+v want 8 err=%v", usageAfter, err)
	}

	// 删除画布 B：最后一个画布引用释放，res-shared 立即进入删除 outbox，res-external 因素材/任务引用继续保留。
	if err := projects.DeleteCurrentUserCanvasProject(ctx, "canvas-hd-B"); err != nil {
		t.Fatalf("delete canvas B: %v", err)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-shared"); err == nil {
		t.Fatal("shared resource must be deleted immediately after last referencing canvas is deleted")
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-external"); err != nil {
		t.Fatalf("asset/task referenced resource must stay ready: %v", err)
	}
	usageFinal, err := env.storage.CachedAccountFileStorageUsage(userID)
	if err != nil || usageFinal.UsedBytes != 4 {
		t.Fatalf("usage after B hard delete = %+v want 4 err=%v", usageFinal, err)
	}
	// 删除 worker 事务外清理实际对象：4 个无引用对象删除，仍被引用对象保留。
	runResourceDeletionWorkerBriefly(t, env.storage, func() bool {
		var remaining int64
		if err := store.Model(&storagemodel.ResourceDeletionJob{}).Count(&remaining).Error; err != nil {
			return false
		}
		return remaining == 0
	})
	for _, id := range []string{"res-release-main", "res-release-cand", "res-doc", "res-shared"} {
		path, pathErr := storagesvc.LocalObjectPath("users/" + userID + "/image/" + id + ".png")
		if pathErr != nil {
			t.Fatal(pathErr)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Fatalf("object for %s should be deleted, stat err=%v", id, statErr)
		}
	}
	for _, id := range []string{"res-external"} {
		path, pathErr := storagesvc.LocalObjectPath("users/" + userID + "/image/" + id + ".png")
		if pathErr != nil {
			t.Fatal(pathErr)
		}
		if _, statErr := os.Stat(path); statErr != nil {
			t.Fatalf("referenced object %s must remain: %v", id, statErr)
		}
	}
}

func TestCanvasHardDeleteObjectDeletionFailureRetriesAndConcurrentDelete(t *testing.T) {
	withRetentionTempDataDir(t)
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(env)
	const userID = "user-hd-fail"
	ctx := canvasTestContext(userID)
	seedRetentionResource(t, store, userID, "res-hd-fail")
	createRetentionCanvasWithNode(t, projects, ctx, "canvas-hd-fail", "node-fail", "")
	if _, err := projects.CreateCanvasMediaVersion(ctx, "canvas-hd-fail", canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-hd-fail", NodeID: "node-fail", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media:    json.RawMessage(`{"storageKey":"resource:res-hd-fail"}`),
		DedupKey: "ver-hd-fail",
	}); err != nil {
		t.Fatal(err)
	}
	// 并发触发同一画布硬删：只登记一次删除 outbox，幂等不报错。
	var wg sync.WaitGroup
	delErrs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			delErrs[index] = projects.DeleteCurrentUserCanvasProject(ctx, "canvas-hd-fail")
		}(i)
	}
	wg.Wait()
	for _, err := range delErrs {
		if err != nil {
			t.Fatalf("concurrent hard delete error: %v", err)
		}
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("resource_id = ?", "res-hd-fail").Find(&jobs).Error; err != nil || len(jobs) != 1 {
		t.Fatalf("concurrent hard delete must enqueue exactly one job: jobs=%+v err=%v", jobs, err)
	}
	job := jobs[0]
	// 制造对象删除失败：把目标文件替换为非空目录，使 os.Remove 失败并保留 outbox 重试。
	path, err := storagesvc.LocalObjectPath("users/" + userID + "/image/res-hd-fail.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove seed object: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(path, "blocker"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "blocker", "child"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	runResourceDeletionWorkerBriefly(t, env.storage, func() bool {
		var current storagemodel.ResourceDeletionJob
		if err := store.Where("id = ?", job.ID).First(&current).Error; err != nil {
			return false
		}
		return current.Attempts >= 1 && current.Status == storagedto.ResourceDeletionStatusPending && current.LastError != ""
	})
	// 修复对象路径并到期重试：worker 删除实际对象并移除 outbox 行。
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := storagesvc.PutLocalObject("users/"+userID+"/image/res-hd-fail.png", []byte("again")); err != nil {
		t.Fatal(err)
	}
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("id = ?", job.ID).
		Update("next_attempt_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	runResourceDeletionWorkerBriefly(t, env.storage, func() bool {
		var remaining int64
		if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("id = ?", job.ID).Count(&remaining).Error; err != nil {
			return false
		}
		return remaining == 0
	})
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("object should be deleted after successful retry: stat err=%v", statErr)
	}
}

func TestCanvasHardDeleteConcurrentNewReferencePreventsDeletingReferencedResource(t *testing.T) {
	withRetentionTempDataDir(t)
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(env)
	const userID = "user-hd-race"
	ctx := canvasTestContext(userID)
	seedRetentionResource(t, store, userID, "res-hd-race")
	createRetentionCanvasWithNode(t, projects, ctx, "canvas-hd-race-A", "node-race-A", "")
	createRetentionCanvasWithNode(t, projects, ctx, "canvas-hd-race-B", "node-race-B", "")
	if _, err := projects.CreateCanvasMediaVersion(ctx, "canvas-hd-race-A", canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-hd-race-A", NodeID: "node-race-A", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media:    json.RawMessage(`{"storageKey":"resource:res-hd-race"}`),
		DedupKey: "ver-hd-race-A",
	}); err != nil {
		t.Fatal(err)
	}
	// 画布 A 立即硬删与画布 B 登记同一资源并发：锁序保证要么 B 引用先生效保留资源，要么 A 先删导致 B 登记失败。
	var deleteErr, createErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		deleteErr = projects.DeleteCurrentUserCanvasProject(ctx, "canvas-hd-race-A")
	}()
	go func() {
		defer wg.Done()
		_, createErr = projects.CreateCanvasMediaVersion(ctx, "canvas-hd-race-B", canvassvc.CanvasMediaVersionCreateRequest{
			ID: "ver-hd-race-B", NodeID: "node-race-B", Source: canvassvc.CanvasMediaVersionSourceGenerate,
			Media:    json.RawMessage(`{"storageKey":"resource:res-hd-race"}`),
			DedupKey: "ver-hd-race-B",
		})
	}()
	wg.Wait()
	if deleteErr != nil {
		t.Fatalf("hard delete during concurrent registration: %v", deleteErr)
	}
	resourceReady := true
	if _, err := storagerepository.NewStore(store).GetResource("res-hd-race"); err != nil {
		resourceReady = false
	}
	page, err := projects.ListCanvasMediaVersions(ctx, "canvas-hd-race-B", "node-race-B", 1, 20)
	if err != nil {
		t.Fatalf("list B versions: %v", err)
	}
	hasReference := page.Total > 0
	if createErr == nil && !hasReference {
		t.Fatalf("create succeeded but B version missing: page=%+v", page)
	}
	if hasReference && !resourceReady {
		t.Fatal("live canvas reference exists while resource already deleted")
	}
	if createErr != nil && resourceReady {
		t.Fatalf("registration failed while resource still ready: %v", createErr)
	}
	if createErr != nil && !errors.As(createErr, new(*kernel.AppError)) && !strings.Contains(createErr.Error(), "missing") {
		t.Fatalf("unexpected registration error: %v", createErr)
	}
}
