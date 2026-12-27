package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	agentapp "mfncanvas/internal/modules/agent/application"
	agentmodel "mfncanvas/internal/modules/agent/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/modules/canvas/document"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationsvc "mfncanvas/internal/modules/generation/service"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"
)

func waitTestSignal(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(8 * time.Second):
		t.Fatal(label)
	}
}

func awaitTestError(t *testing.T, ch <-chan error, label string) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(8 * time.Second):
		t.Fatal(label)
		return nil
	}
}

// watchStorageQuotaAcquire 注册配额锁进入观察钩子，返回缓冲信号通道；
// 每次目标 userID 调用 WithQuota 抵达锁等待点前发送一次信号，避免用 time.Sleep 赌 goroutine 调度。
func watchStorageQuotaAcquire(t *testing.T, env *bootstrapTestEnv, userID string, buf int) <-chan struct{} {
	t.Helper()
	entered := make(chan struct{}, buf)
	unregister := env.storageRuntime.OnQuotaAcquire(func(key string) {
		if key != userID {
			return
		}
		select {
		case entered <- struct{}{}:
		default:
		}
	})
	t.Cleanup(unregister)
	return entered
}

// holdStorageQuota 占用账号级配额锁（与 storage.Runtime.WithQuota 同一把锁），用于观察其他用例是否在事务内等待它。
func holdStorageQuota(t *testing.T, env *bootstrapTestEnv, userID string) func() {
	t.Helper()
	held := make(chan struct{})
	releaseCh := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = env.storageRuntime.WithQuota(userID, func() error {
			close(held)
			<-releaseCh
			return nil
		})
	}()
	waitTestSignal(t, held, "无法占用存储配额锁")
	var once sync.Once
	release := func() {
		once.Do(func() {
			close(releaseCh)
			<-done
		})
	}
	t.Cleanup(release)
	return release
}

// assertNoHeldDBWriteLock 断言等待配额锁的用例尚未开启写事务/持有画布锁：
// 若先拿画布 owner 锁再等配额锁，反向并发时（建单持有配额等待画布锁）会形成死锁。
func assertNoHeldDBWriteLock(t *testing.T, store *gorm.DB, ownerKey, label string) {
	t.Helper()
	probe := make(chan error, 1)
	go func() {
		probe <- store.Transaction(func(tx *gorm.DB) error {
			return tx.Exec("UPDATE canvas_projects SET revision = revision WHERE owner_key = ?", ownerKey).Error
		})
	}()
	select {
	case err := <-probe:
		if err != nil {
			t.Fatalf("%s: 探针事务失败: %v", label, err)
		}
	case <-time.After(1200 * time.Millisecond):
		t.Fatalf("%s: 在等待存储配额锁前已持有数据库写事务/画布锁（锁顺序反转）", label)
	}
}

// TestCanvasAndAssetMutationAcquireQuotaBeforeCanvasLock 固化跨模块锁顺序：
// 存储配额锁（WithQuota）必须先于账号级画布锁（LockCanvasOwnerTx）与数据库写事务。
func TestCanvasAndAssetMutationAcquireQuotaBeforeCanvasLock(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	const userID = "u-lock-order"
	ctx := canvasTestContext(userID)
	projects := testProjectsForEnv(env)
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-lock-order", canvassvc.CanvasOperationsRequest{
		MutationID: "lock-order-create",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-lock-order", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"锁序"`)}}},
	}); err != nil {
		t.Fatalf("create canvas: %v", err)
	}

	release := holdStorageQuota(t, env, userID)
	quotaEntered := watchStorageQuotaAcquire(t, env, userID, 2)
	canvasDone := make(chan error, 1)
	go func() {
		_, err := projects.ApplyCanvasOperations(ctx, "canvas-lock-order", canvassvc.CanvasOperationsRequest{
			MutationID: "lock-order-title", BaseRevision: 1,
			Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"锁序2"`), BeforeValue: json.RawMessage(`"锁序"`)}},
		})
		canvasDone <- err
	}()
	waitTestSignal(t, quotaEntered, "画布写入未推进到配额锁等待点")
	assertNoHeldDBWriteLock(t, store, userID, "画布写入")

	actor := usersdto.AuthUser{ID: userID, Username: userID, Role: usersdto.UserRoleUser}
	upsertDone := make(chan error, 1)
	go func() {
		_, err := env.users.UpsertCurrentAssetJSON(actor, "asset-lock-order", json.RawMessage(`{"id":"asset-lock-order","kind":"image","title":"锁序素材","category":"material","status":"confirmed","data":{"storageKey":"resource:res-lock","width":100,"height":100,"bytes":10,"mimeType":"image/png"},"tags":[]}`))
		upsertDone <- err
	}()
	waitTestSignal(t, quotaEntered, "素材写入未推进到配额锁等待点")
	assertNoHeldDBWriteLock(t, store, userID, "素材写入")

	release()
	if err := awaitTestError(t, canvasDone, "画布写入未完成"); err != nil {
		t.Fatalf("canvas apply: %v", err)
	}
	if err := awaitTestError(t, upsertDone, "素材写入未完成"); err != nil {
		t.Fatalf("asset upsert: %v", err)
	}
}

func createLockOrderCanvas(t *testing.T, projects interface {
	ApplyCanvasOperations(context.Context, string, canvassvc.CanvasOperationsRequest) (canvassvc.CanvasOperationsResult, error)
}, ctx context.Context, canvasID string) {
	t.Helper()
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "create-" + canvasID,
		Operations: []document.Operation{{Type: "create_canvas", ID: canvasID, Patch: map[string]json.RawMessage{"title": json.RawMessage(`"锁序删除画布"`)}}},
	}); err != nil {
		t.Fatalf("create canvas %s: %v", canvasID, err)
	}
}

// TestCanvasDeletePathsAcquireQuotaBeforeDBTransaction 固化三条删除路径的锁顺序：
// 单画布删除、批量删除、媒体版本删除都必须在第一个数据库事务/画布锁之前取得账号存储配额锁，
// 等待配额锁期间不得落库或持有数据库写事务。
func TestCanvasDeletePathsAcquireQuotaBeforeDBTransaction(t *testing.T) {
	t.Run("single-delete", func(t *testing.T) {
		store := openTestStore(t)
		env := newBootstrapTestEnv(t, store)
		projects := testProjectsForEnv(env)
		const userID = "u-lock-delete-single"
		ctx := canvasTestContext(userID)
		const canvasID = "canvas-lock-delete-single"
		createLockOrderCanvas(t, projects, ctx, canvasID)
		var quotaCalls atomic.Int32
		entered := make(chan struct{})
		var enteredOnce sync.Once
		baseQuota := projects.WithQuota
		projects.WithQuota = func(userID string, fn func() error) error {
			quotaCalls.Add(1)
			enteredOnce.Do(func() { close(entered) })
			return baseQuota(userID, fn)
		}
		release := holdStorageQuota(t, env, userID)
		done := make(chan error, 1)
		go func() { done <- projects.DeleteCurrentUserCanvasProject(ctx, canvasID) }()
		waitTestSignal(t, entered, "单画布删除未推进到配额锁等待点")
		if quotaCalls.Load() != 1 {
			t.Fatalf("单画布删除必须在数据库事务前获取配额锁，quotaCalls=%d", quotaCalls.Load())
		}
		assertNoHeldDBWriteLock(t, store, userID, "单画布删除")
		select {
		case err := <-done:
			t.Fatalf("配额锁释放前单画布删除不得完成: %v", err)
		default:
		}
		meta, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(userID, canvasID)
		if err != nil || !found {
			t.Fatalf("等待配额锁期间不得删除画布: meta=%+v found=%v err=%v", meta, found, err)
		}
		release()
		if err := awaitTestError(t, done, "单画布删除未完成"); err != nil {
			t.Fatalf("single delete: %v", err)
		}
		meta, found, err = canvasrepository.NewStore(store).FindUserCanvasProjectMeta(userID, canvasID)
		if err != nil || found {
			t.Fatalf("放行后画布必须立即物理硬删: meta=%+v found=%v err=%v", meta, found, err)
		}
	})

	t.Run("batch-delete", func(t *testing.T) {
		store := openTestStore(t)
		env := newBootstrapTestEnv(t, store)
		projects := testProjectsForEnv(env)
		const userID = "u-lock-delete-batch"
		ctx := canvasTestContext(userID)
		ids := []string{"canvas-lock-delete-batch-a", "canvas-lock-delete-batch-b"}
		for _, id := range ids {
			createLockOrderCanvas(t, projects, ctx, id)
		}
		var quotaCalls atomic.Int32
		entered := make(chan struct{})
		var enteredOnce sync.Once
		baseQuota := projects.WithQuota
		projects.WithQuota = func(userID string, fn func() error) error {
			quotaCalls.Add(1)
			enteredOnce.Do(func() { close(entered) })
			return baseQuota(userID, fn)
		}
		release := holdStorageQuota(t, env, userID)
		done := make(chan error, 1)
		go func() { done <- projects.DeleteCurrentUserCanvasProjects(ctx, ids) }()
		waitTestSignal(t, entered, "批量删除未推进到配额锁等待点")
		if quotaCalls.Load() != 1 {
			t.Fatalf("批量删除必须在数据库事务前获取配额锁，quotaCalls=%d", quotaCalls.Load())
		}
		assertNoHeldDBWriteLock(t, store, userID, "批量删除")
		select {
		case err := <-done:
			t.Fatalf("配额锁释放前批量删除不得完成: %v", err)
		default:
		}
		for _, id := range ids {
			meta, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(userID, id)
			if err != nil || !found {
				t.Fatalf("等待配额锁期间不得删除画布 %s: meta=%+v found=%v err=%v", id, meta, found, err)
			}
		}
		release()
		if err := awaitTestError(t, done, "批量删除未完成"); err != nil {
			t.Fatalf("batch delete: %v", err)
		}
		for _, id := range ids {
			meta, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(userID, id)
			if err != nil || found {
				t.Fatalf("放行后画布 %s 必须立即物理硬删: meta=%+v found=%v err=%v", id, meta, found, err)
			}
		}
	})

	t.Run("delete-media-version", func(t *testing.T) {
		store := openTestStore(t)
		env := newBootstrapTestEnv(t, store)
		projects := testProjectsForEnv(env)
		const userID = "u-lock-delete-version"
		ctx := canvasTestContext(userID)
		const canvasID = "canvas-lock-delete-version"
		createLockOrderCanvas(t, projects, ctx, canvasID)
		node, _ := json.Marshal(map[string]any{
			"id": "node-lock-version", "type": "image", "title": "版本节点",
			"metadata": map[string]any{"content": "https://cdn.example/node-lock-version.png"},
		})
		if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
			MutationID: "lock-order-version-node", BaseRevision: 1,
			Operations: []document.Operation{{Type: "create_node", Node: node}},
		}); err != nil {
			t.Fatalf("create version node: %v", err)
		}
		const versionID = "ver-lock-delete"
		if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
			ID: versionID, NodeID: "node-lock-version", Source: canvassvc.CanvasMediaVersionSourceGenerate,
			Media: json.RawMessage(`{"content":"https://cdn.example/ver-lock-delete.png"}`), DedupKey: versionID,
		}); err != nil {
			t.Fatalf("create deletable media version: %v", err)
		}
		var quotaCalls atomic.Int32
		entered := make(chan struct{})
		var enteredOnce sync.Once
		baseQuota := projects.WithQuota
		projects.WithQuota = func(userID string, fn func() error) error {
			quotaCalls.Add(1)
			enteredOnce.Do(func() { close(entered) })
			return baseQuota(userID, fn)
		}
		release := holdStorageQuota(t, env, userID)
		done := make(chan error, 1)
		go func() { done <- projects.DeleteCanvasMediaVersion(ctx, canvasID, versionID) }()
		waitTestSignal(t, entered, "媒体版本删除未推进到配额锁等待点")
		if quotaCalls.Load() != 1 {
			t.Fatalf("媒体版本删除必须在数据库事务前获取配额锁，quotaCalls=%d", quotaCalls.Load())
		}
		assertNoHeldDBWriteLock(t, store, userID, "媒体版本删除")
		select {
		case err := <-done:
			t.Fatalf("配额锁释放前媒体版本删除不得完成: %v", err)
		default:
		}
		if _, found, err := canvasrepository.NewStore(store).GetCanvasMediaVersion(userID, canvasID, versionID); err != nil || !found {
			t.Fatalf("等待配额锁期间不得删除版本: found=%v err=%v", found, err)
		}
		release()
		if err := awaitTestError(t, done, "媒体版本删除未完成"); err != nil {
			t.Fatalf("delete media version: %v", err)
		}
		if _, found, err := canvasrepository.NewStore(store).GetCanvasMediaVersion(userID, canvasID, versionID); err != nil || found {
			t.Fatalf("放行后版本必须被删除: found=%v err=%v", found, err)
		}
	})
}

// TestCanvasDeleteConcurrentWithTaskCreateAndSaveBarrier 在 SQLite 与 PostgreSQL 上验证删除与建单/保存的并发屏障：
// 删除持有配额锁时建单/保存不会先开启数据库事务；建单/保存持有配额锁直到事务提交时删除必须等待，反向时序不死锁。
func TestCanvasDeleteConcurrentWithTaskCreateAndSaveBarrier(t *testing.T) {
	for _, driver := range []string{lockOrderDualDBDriverPostgres} {
		driver := driver
		t.Run(driver, func(t *testing.T) {
			skipUnlessLockOrderDriver(t, driver)

			t.Run("delete-holds-quota-blocks-task-create-and-save", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				staged := stageApprovedMediaPayment(t, f)
				projects := testProjectsForEnv(f.env)
				ctx := canvasTestContext(f.userID)
				meta, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(f.userID, f.canvasID)
				if err != nil || !found || meta.Revision < 1 {
					t.Fatalf("read canvas meta: meta=%+v found=%v err=%v", meta, found, err)
				}
				entered := make(chan struct{})
				releaseBlock := make(chan struct{})
				var once sync.Once
				baseQuota := projects.WithQuota
				blocked := projects
				blocked.WithQuota = func(userID string, fn func() error) error {
					return baseQuota(userID, func() error {
						once.Do(func() {
							close(entered)
							<-releaseBlock
						})
						return fn()
					})
				}
				deleteDone := make(chan error, 1)
				go func() { deleteDone <- blocked.DeleteCurrentUserCanvasProject(ctx, f.canvasID) }()
				waitTestSignal(t, entered, "删除未进入配额锁")
				quotaEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 2)

				var broadcasts atomic.Int32
				taskDone := make(chan error, 1)
				go func() {
					_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
					taskDone <- err
				}()
				saveDone := make(chan error, 1)
				go func() {
					_, err := projects.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
						MutationID: "lock-delete-save-barrier", BaseRevision: meta.Revision,
						Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"并发保存"`), BeforeValue: json.RawMessage(`"计费画布"`)}},
					})
					saveDone <- err
				}()
				waitTestSignal(t, quotaEntered, "建单/保存第一个协程未推进到配额锁等待点")
				waitTestSignal(t, quotaEntered, "建单/保存第二个协程未推进到配额锁等待点")
				assertNoHeldDBWriteLock(t, store, f.userID, "删除持有配额锁等待建单/保存")
				select {
				case err := <-taskDone:
					t.Fatalf("删除提交前建单不得完成: %v", err)
				case err := <-saveDone:
					t.Fatalf("删除提交前保存不得完成: %v", err)
				default:
				}
				select {
				case err := <-deleteDone:
					t.Fatalf("删除屏障尚未放行: %v", err)
				default:
				}
				close(releaseBlock)
				if err := awaitTestError(t, deleteDone, "删除未完成"); err != nil {
					t.Fatalf("delete: %v", err)
				}
				taskErr := awaitTestError(t, taskDone, "建单未完成（可能死锁）")
				saveErr := awaitTestError(t, saveDone, "保存未完成（可能死锁）")
				if taskErr == nil {
					t.Fatal("画布已删除后建单必须因画布不存在失败，而不是提交无归属任务")
				}
				if saveErr == nil {
					t.Fatal("画布已删除后保存必须失败，而不是复活/写入已删画布")
				}
				var taskAppErr, saveAppErr *kernel.AppError
				if !errors.As(taskErr, &taskAppErr) || taskAppErr.Status != 404 {
					t.Fatalf("建单失败应为 404 画布不存在，got %v", taskErr)
				}
				if !errors.As(saveErr, &saveAppErr) || saveAppErr.Status != 404 {
					t.Fatalf("保存失败应为 404 画布不存在，got %v", saveErr)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 0 || orders != 0 || ledger != 0 || broadcasts.Load() != 0 {
					t.Fatalf("删除后建单回滚零副作用异常: tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
				meta, found, err = canvasrepository.NewStore(store).FindUserCanvasProjectMeta(f.userID, f.canvasID)
				if err != nil || found {
					t.Fatalf("画布必须已立即物理硬删: meta=%+v found=%v err=%v", meta, found, err)
				}
			})

			t.Run("task-create-holds-quota-blocks-delete-until-commit", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				staged := stageApprovedMediaPayment(t, f)
				projects := testProjectsForEnv(f.env)
				ctx := canvasTestContext(f.userID)
				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				releaseBlock := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_delete_blocked_by_task"
				if err := store.Callback().Create().After("gorm:create").Register(callbackName, func(tx *gorm.DB) {
					if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "tasks" {
						return
					}
					once.Do(func() {
						close(entered)
						<-releaseBlock
					})
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = store.Callback().Create().Remove(callbackName) })
				var broadcasts atomic.Int32
				taskDone := make(chan error, 1)
				go func() {
					_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
					taskDone <- err
				}()
				waitTestSignal(t, entered, "建单事务未进入 tasks 写入")
				deleteEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 1)
				deleteDone := make(chan error, 1)
				go func() { deleteDone <- projects.DeleteCurrentUserCanvasProject(ctx, f.canvasID) }()
				waitTestSignal(t, deleteEntered, "删除未推进到配额锁等待点")
				select {
				case err := <-deleteDone:
					t.Fatalf("建单事务未提交前删除不得完成（应等待配额锁）: %v", err)
				default:
				}
				armed.Store(false)
				close(releaseBlock)
				if err := awaitTestError(t, taskDone, "建单未完成"); err != nil {
					t.Fatalf("blocked create task: %v", err)
				}
				if err := awaitTestError(t, deleteDone, "删除未完成（可能死锁）"); err != nil {
					t.Fatalf("delete after task commit: %v", err)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || broadcasts.Load() != 1 {
					t.Fatalf("建单与删除并发后业务结果异常: tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
				meta, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(f.userID, f.canvasID)
				if err != nil || found {
					t.Fatalf("建单提交后删除必须立即物理硬删: meta=%+v found=%v err=%v", meta, found, err)
				}
			})

			t.Run("save-holds-quota-blocks-delete-until-commit", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				projects := testProjectsForEnv(f.env)
				ctx := canvasTestContext(f.userID)
				entered := make(chan struct{})
				releaseBlock := make(chan struct{})
				var once sync.Once
				baseQuota := projects.WithQuota
				blockedSave := projects
				blockedSave.WithQuota = func(userID string, fn func() error) error {
					return baseQuota(userID, func() error {
						once.Do(func() {
							close(entered)
							<-releaseBlock
						})
						return fn()
					})
				}
				saveDone := make(chan error, 1)
				go func() {
					_, err := blockedSave.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
						MutationID: "lock-save-blocks-delete", BaseRevision: 1,
						Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"删除前保存"`), BeforeValue: json.RawMessage(`"计费画布"`)}},
					})
					saveDone <- err
				}()
				waitTestSignal(t, entered, "保存未进入配额锁")
				deleteEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 1)
				deleteDone := make(chan error, 1)
				go func() { deleteDone <- projects.DeleteCurrentUserCanvasProject(ctx, f.canvasID) }()
				waitTestSignal(t, deleteEntered, "删除未推进到配额锁等待点")
				select {
				case err := <-deleteDone:
					t.Fatalf("保存持有配额锁期间删除不得完成: %v", err)
				default:
				}
				assertNoHeldDBWriteLock(t, store, f.userID, "删除等待保存释放配额锁")
				close(releaseBlock)
				if err := awaitTestError(t, saveDone, "保存未完成"); err != nil {
					t.Fatalf("save before delete: %v", err)
				}
				if err := awaitTestError(t, deleteDone, "删除未完成（可能死锁）"); err != nil {
					t.Fatalf("delete after save: %v", err)
				}
				meta, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(f.userID, f.canvasID)
				if err != nil || found {
					t.Fatalf("保存提交后删除必须立即物理硬删: meta=%+v found=%v err=%v", meta, found, err)
				}
			})
		})
	}
}

func lockOrderAuthHooks() agentAccountHooks {
	return agentAccountHooks{
		SuspendUserRunsTx: func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
			return agentapp.SuspendUserRunsInTx(ctx, tx, userID)
		},
		StopUserRuns: func(context.Context, string, []string) error { return nil },
	}
}

// TestDeactivationAndPaidTaskCreationOppositeOrdering 用真实账号事务与建单事务验证两个相反时序：
// 账号停用先持锁时，建单等待并明确返回 account_disabled 且零账单/任务/授权消费/广播；
// 建单先持锁时，停用等待至建单提交后再生效，后续收费建单被拒绝。
func runDeactivationAndPaidTaskCreationOppositeOrdering(t *testing.T, newFixture func(t *testing.T) *billingChainFixture) {
	t.Run("deactivation-first-blocks-paid-task", func(t *testing.T) {
		f := newFixture(t)
		authSvc := newAuthApplication(f.store, usersapp.New(f.store, usersapp.Deps{}), lockOrderAuthHooks())
		admin, err := authSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
			Username: "lock-admin-a", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
		}, "Secret12345!")
		if err != nil {
			t.Fatalf("create admin: %v", err)
		}
		staged := stageApprovedMediaPaymentWith(t, f, "call-lock-a", "并发停用", 100)
		accountBefore, err := billingrepository.NewStore(f.store).GetOrCreateCreditAccount(f.userID)
		if err != nil {
			t.Fatal(err)
		}

		var armed atomic.Bool
		armed.Store(true)
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		const callbackName = "test_lock_order_deactivate_first"
		if err := f.store.Callback().Update().After("gorm:update").Register(callbackName, func(tx *gorm.DB) {
			if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "users" {
				return
			}
			once.Do(func() {
				close(entered)
				<-release
			})
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.store.Callback().Update().Remove(callbackName) })

		deactivateDone := make(chan error, 1)
		go func() {
			_, err := authSvc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
				ID: f.userID, Username: "u-agent-billing", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
			}, "")
			deactivateDone <- err
		}()
		waitTestSignal(t, entered, "停用事务未进入 users 更新")

		var broadcasts atomic.Int32
		createDone := make(chan error, 1)
		go func() {
			_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
			createDone <- err
		}()
		select {
		case err := <-createDone:
			t.Fatalf("停用事务未提交前建单不得提前完成: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		armed.Store(false)
		close(release)

		if err := awaitTestError(t, deactivateDone, "停用事务未完成"); err != nil {
			t.Fatalf("deactivate: %v", err)
		}
		createErr := awaitTestError(t, createDone, "建单事务未完成")
		var appErr *kernel.AppError
		if !errors.As(createErr, &appErr) || appErr.Reason != "account_disabled" {
			t.Fatalf("停用后建单必须返回 account_disabled, got %v", createErr)
		}
		tasks, orders, ledger := countBillingRows(t, f.store, f.userID)
		if tasks != 0 || orders != 0 || ledger != 0 || broadcasts.Load() != 0 {
			t.Fatalf("停用后建单不得留下任务/账单/流水/广播: tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
		}
		accountAfter, err := billingrepository.NewStore(f.store).GetOrCreateCreditAccount(f.userID)
		if err != nil {
			t.Fatal(err)
		}
		if accountAfter.AvailableMicrocredits != accountBefore.AvailableMicrocredits || accountAfter.ReservedMicrocredits != accountBefore.ReservedMicrocredits {
			t.Fatalf("停用后建单不得预占余额: before=%+v after=%+v", accountBefore, accountAfter)
		}
		var attempt agentmodel.ExecutionAttempt
		if err := f.store.Where("intent_id = ?", staged.card.Intent.ID).First(&attempt).Error; err != nil || attempt.State != "ready" {
			t.Fatalf("停用后授权尝试必须仍为 ready: %+v err=%v", attempt, err)
		}
	})

	t.Run("paid-task-first-blocks-deactivation-until-commit", func(t *testing.T) {
		f := newFixture(t)
		authSvc := newAuthApplication(f.store, usersapp.New(f.store, usersapp.Deps{}), lockOrderAuthHooks())
		admin, err := authSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
			Username: "lock-admin-b", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
		}, "Secret12345!")
		if err != nil {
			t.Fatalf("create admin: %v", err)
		}
		staged := stageApprovedMediaPaymentWith(t, f, "call-lock-b", "并发建单", 100)

		var armed atomic.Bool
		armed.Store(true)
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		const callbackName = "test_lock_order_paid_task_first"
		if err := f.store.Callback().Create().After("gorm:create").Register(callbackName, func(tx *gorm.DB) {
			if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "tasks" {
				return
			}
			once.Do(func() {
				close(entered)
				<-release
			})
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.store.Callback().Create().Remove(callbackName) })

		var broadcasts atomic.Int32
		createDone := make(chan error, 1)
		go func() {
			_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
			createDone <- err
		}()
		waitTestSignal(t, entered, "建单事务未进入 tasks 写入")
		if broadcasts.Load() != 0 {
			t.Fatal("事务提交前不得广播")
		}

		deactivateDone := make(chan error, 1)
		go func() {
			_, err := authSvc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
				ID: f.userID, Username: "u-agent-billing", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
			}, "")
			deactivateDone <- err
		}()
		select {
		case err := <-deactivateDone:
			t.Fatalf("建单事务未提交前停用不得提前完成: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		armed.Store(false)
		close(release)

		if err := awaitTestError(t, createDone, "建单事务未完成"); err != nil {
			t.Fatalf("create quoted task: %v", err)
		}
		if err := awaitTestError(t, deactivateDone, "停用事务未完成"); err != nil {
			t.Fatalf("deactivate: %v", err)
		}
		tasks, orders, ledger := countBillingRows(t, f.store, f.userID)
		if tasks != 1 || orders != 1 || ledger != 1 || broadcasts.Load() != 1 {
			t.Fatalf("建单提交结果异常: tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
		}
		var attempt agentmodel.ExecutionAttempt
		if err := f.store.Where("intent_id = ?", staged.card.Intent.ID).First(&attempt).Error; err != nil || attempt.State != "claimed" {
			t.Fatalf("建单成功后授权尝试必须为 claimed: %+v err=%v", attempt, err)
		}
		account, ok, err := userssvc.FindAuthAccountByID(f.store, f.userID)
		if err != nil || !ok || account.Status != userssvc.AuthStatusBan {
			t.Fatalf("停用事务应在建单提交后生效: account=%+v ok=%v err=%v", account, ok, err)
		}

		actor := generationapp.Actor{ID: f.userID, Role: string(usersdto.UserRoleUser)}
		input := map[string]any{
			"mode": "image", "operation": "image", "prompt": "停用后拒绝",
			"config":          map[string]any{"channelId": f.channelID, "model": f.modelKey, "count": "1"},
			"referenceImages": []any{}, "referenceVideos": []any{}, "referenceAudios": []any{},
		}
		_, err = f.env.generation.CreateTask(context.Background(), actor, generationsvc.CreateTaskRequest{
			Type: "canvas_image", Operation: "image", Prompt: "停用后拒绝", Input: input,
			Source: "canvas", SourceID: f.canvasID, NodeID: "node-after-ban",
			ClientTaskID: "after-ban-client-task", IdempotencyKey: "after-ban-key",
		})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != "account_disabled" {
			t.Fatalf("停用后的新收费建单必须被拒绝: %v", err)
		}
		tasksAfter, ordersAfter, ledgerAfter := countBillingRows(t, f.store, f.userID)
		if tasksAfter != 1 || ordersAfter != 1 || ledgerAfter != 1 {
			t.Fatalf("停用后拒绝的新建单不得新增副作用: tasks=%d orders=%d ledger=%d", tasksAfter, ordersAfter, ledgerAfter)
		}
	})
}
