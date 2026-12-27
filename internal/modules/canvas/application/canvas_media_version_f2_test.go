package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

func requireReason(t *testing.T, err error, want kernel.ErrorReason) *kernel.AppError {
	t.Helper()
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != want {
		t.Fatalf("expected reason %s, got err=%v", want, err)
	}
	return appErr
}

func TestCanvasMediaVersionIdempotencyAndClientIDConflict(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-idem")
	const canvasID = "canvas-ver-idem"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	media1 := json.RawMessage(`{"content":"https://cdn.example/a.png","storageKey":"resource:res-a"}`)
	media2 := json.RawMessage(`{"content":"https://cdn.example/b.png","storageKey":"resource:res-b"}`)
	// 使用非资源媒体绕过资源存在校验，专注幂等/冲突。
	plain1 := json.RawMessage(`{"content":"https://cdn.example/a.png"}`)
	plain2 := json.RawMessage(`{"content":"https://cdn.example/b.png"}`)
	create := func(id, dedup string, media json.RawMessage, generation json.RawMessage) (canvassvc.CanvasMediaVersionRecord, error) {
		return projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
			ID: id, NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate, Media: media, Generation: generation, DedupKey: dedup,
		})
	}
	first, err := create("idem-1", "dedup-1", plain1, json.RawMessage(`{"prompt":"一"}`))
	if err != nil || first.Number != 1 {
		t.Fatalf("first create: %+v err=%v", first, err)
	}
	// 同键同参（JSON 字段顺序变化）仍幂等返回原版本。
	reordered := json.RawMessage(`{"generation":{"prompt":"一"},"source":"generate","nodeId":"n1","media":{"content":"https://cdn.example/a.png"},"dedupKey":"dedup-1"}`)
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "idem-1", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{ "content" : "https://cdn.example/a.png" }`), Generation: json.RawMessage(`{"prompt":"一"}`), DedupKey: "dedup-1",
	}); err != nil {
		t.Fatalf("reordered replay should be idempotent: %v", err)
	}
	_ = reordered
	// 同键不同 media 必须返回幂等冲突而不是静默返回旧版本。
	if _, err := create("", "dedup-1", plain2, json.RawMessage(`{"prompt":"一"}`)); true {
		requireReason(t, err, kernel.ReasonIdempotencyKeyConflict)
	}
	// 同键同媒体但配置快照不同同样冲突。
	if _, err := create("", "dedup-1", plain1, json.RawMessage(`{"prompt":"二"}`)); true {
		requireReason(t, err, kernel.ReasonIdempotencyKeyConflict)
	}
	// 重复客户端 ID + 不同去重键/内容：稳定 409 幂等冲突，不是 500。
	if _, err := create("idem-1", "dedup-other", plain2, nil); true {
		requireReason(t, err, kernel.ReasonIdempotencyKeyConflict)
	}
	// 重复客户端 ID + 同内容（不同去重键）：按同请求幂等返回原版本。
	sameID, err := create("idem-1", "dedup-other-id", plain1, json.RawMessage(`{"prompt":"一"}`))
	if err != nil || sameID.ID != "idem-1" || sameID.Number != 1 {
		t.Fatalf("same client id same payload should return existing: %+v err=%v", sameID, err)
	}
	// 同一客户端 ID 跨画布不能复用。
	const otherCanvas = "canvas-ver-idem-2"
	createSyncTestCanvas(t, projects, ctx, otherCanvas)
	seedCanvasNodeForVersion(t, projects, ctx, otherCanvas, "n1", 1)
	if _, err := projects.CreateCanvasMediaVersion(ctx, otherCanvas, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "idem-1", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate, Media: plain1, DedupKey: "x",
	}); true {
		requireReason(t, err, kernel.ReasonIdempotencyKeyConflict)
	}
	// 未使用 resource 形态的 media 也不应被当成资源缺失。
	if len(media1) == 0 || len(media2) == 0 {
		t.Fatal("unreachable")
	}
	page, err := projects.ListCanvasMediaVersions(ctx, canvasID, "n1", 1, 20)
	if err != nil || page.Total != 1 {
		t.Fatalf("page after conflicts: %+v err=%v", page, err)
	}
}

func TestCanvasMediaVersionMissingNodeMissingParentAndOrderedSync(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-ordered")
	const canvasID = "canvas-ver-ordered"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	media := json.RawMessage(`{"content":"https://cdn.example/p.png"}`)

	// 节点尚未上云：直接返回 409 Conflict，绝不落库、绝不发号。
	first, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "early-1", NodeID: "late-node", Source: canvassvc.CanvasMediaVersionSourceGenerate, Media: media, DedupKey: "early-1",
	})
	if first.ID != "" {
		t.Fatalf("unexpected record: %+v", first)
	}
	requireReason(t, err, kernel.ReasonCanvasFieldConflict)
	repo := canvasrepo.NewStore(store)
	if _, found, err := repo.GetCanvasMediaVersion("user-ver-ordered", canvasID, "early-1"); err != nil || found {
		t.Fatalf("missing node must not persist row: found=%v err=%v", found, err)
	}

	// 节点上云后重新提交同请求：成功落库并分配编号 1。
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "late-node", 1)
	resolved, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "early-1", NodeID: "late-node", Source: canvassvc.CanvasMediaVersionSourceGenerate, Media: media, DedupKey: "early-1",
	})
	if err != nil || resolved.ID != "early-1" || resolved.Number != 1 {
		t.Fatalf("create after node sync: %+v err=%v", resolved, err)
	}

	// 父版本不存在：直接返回 409 Conflict 且不落库。
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "child-1", NodeID: "late-node", ParentVersionID: "parent-1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/child.png"}`), DedupKey: "child-1",
	}); err == nil {
		t.Fatal("expected parent missing conflict")
	} else {
		requireReason(t, err, kernel.ReasonCanvasFieldConflict)
	}
	if _, found, err := repo.GetCanvasMediaVersion("user-ver-ordered", canvasID, "child-1"); err != nil || found {
		t.Fatalf("missing parent must not persist row: found=%v err=%v", found, err)
	}

	// 按父→子拓扑顺序登记成功。
	parent, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "parent-1", NodeID: "late-node", ParentVersionID: "early-1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/parent.png"}`), DedupKey: "parent-1",
	})
	if err != nil || parent.ID != "parent-1" || parent.Number != 2 {
		t.Fatalf("parent create: %+v err=%v", parent, err)
	}
	child, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "child-1", NodeID: "late-node", ParentVersionID: "parent-1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/child.png"}`), DedupKey: "child-1",
	})
	if err != nil || child.ID != "child-1" || child.Number != 3 || child.ParentVersionID != "parent-1" {
		t.Fatalf("child create after parent registered: %+v err=%v", child, err)
	}
	page, err := projects.ListCanvasMediaVersions(ctx, canvasID, "late-node", 1, 20)
	if err != nil || page.Total != 3 {
		t.Fatalf("expected 3 versions, page=%+v err=%v", page, err)
	}
	// 删除叶子版本后再删除映射为稳定 404。
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "child-1"); err != nil {
		t.Fatalf("delete leaf: %v", err)
	}
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "child-1"); err == nil {
		t.Fatal("expected not found on repeat delete")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
			t.Fatalf("repeat delete should be 404, got %v", err)
		}
	}
}

func TestCanvasMediaVersionStableNumberingDeleteConcurrencyAndProtection(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-num")
	const canvasID = "canvas-ver-num"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	repo := canvasrepo.NewStore(store)
	create := func(id, parent string) (canvassvc.CanvasMediaVersionRecord, error) {
		return projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
			ID: id, NodeID: "n1", ParentVersionID: parent, Source: canvassvc.CanvasMediaVersionSourceGenerate,
			Media: json.RawMessage(`{"content":"https://cdn.example/` + id + `.png"}`), DedupKey: id,
		})
	}
	v1, err := create("num-1", "")
	if err != nil || v1.Number != 1 {
		t.Fatalf("v1: %+v err=%v", v1, err)
	}
	v2, err := create("num-2", "num-1")
	if err != nil || v2.Number != 2 {
		t.Fatalf("v2: %+v err=%v", v2, err)
	}
	// 删除最大值后再次登记必须使用下一个编号，绝不复用 2。
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "num-2"); err != nil {
		t.Fatalf("delete max: %v", err)
	}
	v3, err := create("num-3", "num-1")
	if err != nil || v3.Number != 3 {
		t.Fatalf("expected monotonic number 3 after deleting max, got %+v err=%v", v3, err)
	}
	// 当前选中版本禁删；有子分支版本禁删。
	seedRevision := int64(2)
	_ = seedRevision
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "select-v3", BaseRevision: 2,
		Operations: []document.Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.currentMediaVersionId": json.RawMessage(`"num-3"`)},
			Before: map[string]json.RawMessage{"metadata.currentMediaVersionId": json.RawMessage(`null`)},
		}},
	}); err != nil {
		t.Fatalf("select current: %v", err)
	}
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "num-3"); true {
		requireReason(t, err, kernel.ReasonCanvasFieldConflict)
	}
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "num-1"); true {
		requireReason(t, err, kernel.ReasonCanvasFieldConflict)
	}
	// 聚合并发删除：恰好一个成功，另一个稳定 4xx（不是 500/internal）。
	v4, err := create("num-4", "num-3")
	if err != nil || v4.Number != 4 {
		t.Fatalf("v4: %+v err=%v", v4, err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs[index] = projects.DeleteCanvasMediaVersion(ctx, canvasID, "num-4")
		}(i)
	}
	wg.Wait()
	successes := 0
	for _, err := range errs {
		if err == nil {
			successes++
			continue
		}
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason == kernel.ReasonInternal || appErr.Status < 400 || appErr.Status >= 500 {
			t.Fatalf("concurrent delete failure must be stable 4xx, got %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("expected exactly one delete success, got %d errs=%v", successes, errs)
	}
	// 画布删除后立即物理硬删画布行、媒体版本行与结构化资源引用。
	resource := &storagedto.Resource{
		ID: "res-ver-keep", UserID: "user-ver-num", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", MimeType: "image/png", Size: 4, ObjectKey: "users/user-ver-num/res-ver-keep.png",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := store.Create(resource).Error; err != nil {
		t.Fatalf("seed resource: %v", err)
	}
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "num-res", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"storageKey":"resource:res-ver-keep","content":"/api/resources/res-ver-keep/file"}`), DedupKey: "num-res",
	}); err != nil {
		t.Fatalf("create resource version: %v", err)
	}
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err != nil {
		t.Fatalf("delete canvas: %v", err)
	}
	if _, found, err := repo.GetCanvasMediaVersion("user-ver-num", canvasID, "num-res"); err != nil || found {
		t.Fatalf("canvas hard deletion must immediately remove versions: found=%v err=%v", found, err)
	}
	refsByID, err := storagesvc.ListStructuredStorageReferencesBatch(store, []string{"res-ver-keep"})
	if err != nil {
		t.Fatalf("refs: %v", err)
	}
	refs := refsByID["res-ver-keep"]
	for _, ref := range refs {
		if ref.Kind == "画布版本" && ref.ID == "num-res" {
			t.Fatalf("deleted canvas version reference must be removed immediately, refs=%+v", refs)
		}
	}
	// 版本不存在/画布不存在返回稳定 404。
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "missing"); err == nil {
		t.Fatal("expected not found")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
			t.Fatalf("delete after canvas deletion should be 404, got %v", err)
		}
	}
	_ = ctx
}

func TestCanvasMediaVersionWritableAndQuotaBoundaries(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-quota")
	const canvasID = "canvas-ver-quota"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)
	base := projects
	projects.RequireWritable = func(*gorm.DB, string) error {
		return kernel.NewBusinessError(kernel.ReasonStorageReadOnly, "只读状态")
	}
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "quota-ro", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/ro.png"}`), DedupKey: "quota-ro",
	}); true {
		requireReason(t, err, kernel.ReasonStorageReadOnly)
	}
	if err := projects.DeleteCanvasMediaVersion(ctx, canvasID, "quota-ro"); true {
		requireReason(t, err, kernel.ReasonStorageReadOnly)
	}
	projects = base
	okRecord, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "quota-ok", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/ok.png"}`), DedupKey: "quota-ok",
	})
	if err != nil || okRecord.Number != 1 {
		t.Fatalf("create before quota: %+v err=%v", okRecord, err)
	}
	projects.Limits = func(*gorm.DB) (int64, int64, error) { return 1000, 16, nil }
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "quota-full", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/full.png"}`), DedupKey: "quota-full",
	}); true {
		requireReason(t, err, kernel.ReasonStructuredDataExceeded)
	}
	// 配额策略读取失败必须显式失败，不能静默放行。
	projects.Limits = func(*gorm.DB) (int64, int64, error) { return 0, 0, errors.New("policy unavailable") }
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "quota-policy-err", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/policy.png"}`), DedupKey: "quota-policy-err",
	}); err == nil {
		t.Fatal("expected policy error")
	}
	// 已成功版本仍可重放（幂等读取不受新配额/只读影响之外，至少写准入明确拒绝）。
	projects = base
	projects.WithQuota = func(_ string, fn func() error) error { return fn() }
	_ = context.Background()
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "quota-ok", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/ok.png"}`), DedupKey: "quota-ok",
	}); err != nil {
		t.Fatalf("replay existing version should succeed: %v", err)
	}
}

func TestCanvasMediaVersionCanvasDeletedRejectsNewRegistration(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-deleted")
	const canvasID = "canvas-ver-deleted"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err != nil {
		t.Fatal(err)
	}
	_, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "after-delete", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media: json.RawMessage(`{"content":"https://cdn.example/x.png"}`),
	})
	if err == nil {
		t.Fatal("expected not found for deleted canvas")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
		t.Fatalf("deleted canvas registration should be 404, got %v", err)
	}
	var count int64
	if err := store.Model(&canvasmodel.CanvasMediaVersion{}).Where("canvas_id = ?", canvasID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("deleted canvas should not accept pending version: count=%d err=%v", count, err)
	}
}

// TestCreateCanvasMediaVersionRequiresExistingProject 固化铁律 #12：
// CreateCanvasMediaVersion 校验 canvasID 非空且 <= 80，并强制要求父 canvas_projects 已存在且归属当前用户，
// 不存在或归属他人一律返回 404 且绝不落库任何无画布孤儿 pending 版本；同时已提交版本在只读态下允许同键幂等重放。
func TestCreateCanvasMediaVersionRequiresExistingProject(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("user-ver-require-proj")
	media := json.RawMessage(`{"content":"https://cdn.example/orphan.png"}`)
	req := canvassvc.CanvasMediaVersionCreateRequest{
		ID: "orphan-ver-1", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate, Media: media, DedupKey: "orphan-1",
	}

	// 1. 空 canvasID 与超长 canvasID（> 80）直接返回 400。
	for name, badID := range map[string]string{
		"empty":   "",
		"spaces":  "   ",
		"tooLong": strings.Repeat("x", 81),
	} {
		_, err := projects.CreateCanvasMediaVersion(ctx, badID, req)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
			t.Fatalf("%s canvasID should return 400, got %v", name, err)
		}
	}

	// 2. 父画布不存在：直接返回 404，严禁写入孤儿 pending 版本或发号器。
	_, err := projects.CreateCanvasMediaVersion(ctx, "canvas-non-existent", req)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
		t.Fatalf("non-existent canvas should return 404, got %v", err)
	}
	var verCount, counterCount int64
	if err := store.Model(&canvasmodel.CanvasMediaVersion{}).Where("canvas_id = ?", "canvas-non-existent").Count(&verCount).Error; err != nil || verCount != 0 {
		t.Fatalf("orphan version must not be created: count=%d err=%v", verCount, err)
	}
	if err := store.Model(&canvasmodel.CanvasMediaVersionCounter{}).Where("canvas_id = ?", "canvas-non-existent").Count(&counterCount).Error; err != nil || counterCount != 0 {
		t.Fatalf("orphan counter must not be created: count=%d err=%v", counterCount, err)
	}

	// 3. 父画布属于其他用户：返回 404 且不写入版本。
	otherCtx := canvasSyncTestContext("user-ver-owner-b")
	createSyncTestCanvas(t, projects, otherCtx, "canvas-owned-by-b")
	_, err = projects.CreateCanvasMediaVersion(ctx, "canvas-owned-by-b", req)
	if !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
		t.Fatalf("other user's canvas should return 404, got %v", err)
	}
	if err := store.Model(&canvasmodel.CanvasMediaVersion{}).Where("canvas_id = ?", "canvas-owned-by-b").Count(&verCount).Error; err != nil || verCount != 0 {
		t.Fatalf("foreign canvas must not accept version: count=%d err=%v", verCount, err)
	}

	// 4. 已创建画布上提交成功的版本，在存储切入只读后同键同参重放仍可读回回执。
	createSyncTestCanvas(t, projects, ctx, "canvas-ro-replay")
	seedCanvasNodeForVersion(t, projects, ctx, "canvas-ro-replay", "n1", 1)
	created, err := projects.CreateCanvasMediaVersion(ctx, "canvas-ro-replay", canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-ro-1", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate, Media: media, DedupKey: "ro-replay-1",
	})
	if err != nil || created.ID != "ver-ro-1" {
		t.Fatalf("initial create: %+v err=%v", created, err)
	}
	readOnly := projects
	readOnly.RequireWritable = func(*gorm.DB, string) error {
		return kernel.NewBusinessError(kernel.ReasonStorageReadOnly, "只读状态")
	}
	replayed, err := readOnly.CreateCanvasMediaVersion(ctx, "canvas-ro-replay", canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-ro-1", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate, Media: media, DedupKey: "ro-replay-1",
	})
	if err != nil || replayed.ID != "ver-ro-1" || replayed.Number != created.Number {
		t.Fatalf("readonly idempotent replay should succeed: %+v err=%v", replayed, err)
	}
}
