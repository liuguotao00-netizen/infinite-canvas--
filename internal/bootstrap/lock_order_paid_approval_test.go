package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/modules/canvas"
	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

// newLockOrderHub 构造真实 RealtimeHub（miniredis 本地房间），用于精确统计提交后广播次数。
func newLockOrderHub(t *testing.T) *canvas.RealtimeHub {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	hub, err := canvas.NewRealtimeHub(client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		hub.Close()
		_ = client.Close()
	})
	return hub
}

// drainLockOrderInvalidates 同步取出当前会话已投递的 invalidate 事件数（本地投递是同步的）。
func drainLockOrderInvalidates(session *canvas.RealtimeSession) int {
	count := 0
	for {
		select {
		case event := <-session.Events:
			if event.Type == "invalidate" {
				count++
			}
		default:
			return count
		}
	}
}

type lockOrderApprovalFixture struct {
	*billingChainFixture
	hub      *canvas.RealtimeHub
	observer *canvas.RealtimeSession
}

// newLockOrderApprovalFixture 用真实装配重建带 RealtimeHub 的 Agent 服务，
// 使收费审批走完整 DecideAction → executePayment → Generation.CreateQuotedTask 生产路径并能统计提交后广播。
func newLockOrderApprovalFixture(t *testing.T, store *gorm.DB) *lockOrderApprovalFixture {
	t.Helper()
	f := newBillingChainFixtureOnStore(t, store, 1_000_000)
	hub := newLockOrderHub(t)
	projects := testProjectsForEnv(f.env)
	projects.Realtime = hub
	f.projects = projects
	svc := wireAgentWithHealth(agentWiringDeps{
		Cfg:           config.Cfg,
		Store:         store,
		CanvasDocs:    f.projects.CanvasDocumentService,
		GenerationApp: f.env.generation,
		UsersApp:      f.env.users,
		ChannelsApp:   f.env.channels,
		SettingsApp:   f.env.settings,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	t.Cleanup(func() { svc.Close(500 * time.Millisecond) })
	f.agent = svc
	observer, _, err := hub.Open(context.Background(), f.userID, f.canvasID)
	if err != nil {
		t.Fatalf("open realtime observer: %v", err)
	}
	t.Cleanup(func() { observer.Close() })
	drainLockOrderInvalidates(observer)
	return &lockOrderApprovalFixture{billingChainFixture: f, hub: hub, observer: observer}
}

// stagePendingMediaPaymentWith 通过真实平台提案入口登记一张待审批收费卡（不批准、不建单、不扣费）。
func stagePendingMediaPaymentWith(t *testing.T, f *billingChainFixture, callID, prompt string, budget float64) agentdto.ActionCard {
	t.Helper()
	ctx := canvasTestContext(f.userID)
	card, err := f.agent.StagePlatformCall(ctx, f.userID, agentdto.PlatformCall{
		ProjectID: f.canvasID, ConversationID: "conv-billing", Execution: "exec-billing", CallID: callID,
		Name: "generate_image", Args: map[string]any{"prompt": prompt, "sourceNodeIds": []any{}},
		Selection: agentdto.ModelSelection{ChannelID: f.channelID, ModelKey: f.modelKey},
		Budget:    budget,
	})
	if err != nil {
		t.Fatalf("stage pending media card: %v", err)
	}
	if card.Intent.Stage != "media" || card.Approval.State != "pending" || card.Attempt.State != "waiting" {
		t.Fatalf("待审批收费卡状态异常: %+v", card)
	}
	return card
}

func decideLockOrderApproval(f *billingChainFixture, card agentdto.ActionCard, key string) (agentdto.ActionCard, error) {
	return f.agent.DecideAction(canvasTestContext(f.userID), f.userID, agentdto.ActionDecision{
		ProjectID: f.canvasID, ConversationID: "conv-billing", ApprovalID: card.Approval.ID,
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: key,
	})
}

func lockOrderCanvasMeta(store *gorm.DB, ownerKey, canvasID string) (canvasmodel.CanvasProject, bool, error) {
	return canvasrepository.NewStore(store).FindUserCanvasProjectMeta(ownerKey, canvasID)
}

func loadLockOrderAttempt(t *testing.T, store *gorm.DB, intentID string) agentmodel.ExecutionAttempt {
	t.Helper()
	var attempt agentmodel.ExecutionAttempt
	if err := store.Where("intent_id = ?", intentID).First(&attempt).Error; err != nil {
		t.Fatalf("read execution attempt: %v", err)
	}
	return attempt
}

func loadLockOrderApproval(t *testing.T, store *gorm.DB, approvalID string) agentmodel.Approval {
	t.Helper()
	var approval agentmodel.Approval
	if err := store.Where("id = ?", approvalID).First(&approval).Error; err != nil {
		t.Fatalf("read approval: %v", err)
	}
	return approval
}

func assertLockOrderAccountState(t *testing.T, store *gorm.DB, userID string, wantAvailable, wantReserved int64) {
	t.Helper()
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(userID)
	if err != nil {
		t.Fatalf("read credit account: %v", err)
	}
	if account.AvailableMicrocredits != wantAvailable || account.ReservedMicrocredits != wantReserved {
		t.Fatalf("算力账户异常 available=%d reserved=%d, want available=%d reserved=%d",
			account.AvailableMicrocredits, account.ReservedMicrocredits, wantAvailable, wantReserved)
	}
}

func registerLockOrderCallback(t *testing.T, store *gorm.DB, name string, callback func(*gorm.DB)) {
	t.Helper()
	if err := store.Callback().Create().After("gorm:create").Register(name, callback); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Callback().Create().Remove(name) })
}

func registerLockOrderUpdateCallback(t *testing.T, store *gorm.DB, name string, callback func(*gorm.DB)) {
	t.Helper()
	if err := store.Callback().Update().After("gorm:update").Register(name, callback); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Callback().Update().Remove(name) })
}

// TestPaidApprovalLockOrderDualDB 用真实收费审批（DecideAction → 建单联合事务）验证 SQLite 与 PostgreSQL 上的锁顺序：
// 审批建单必须先取得最外层存储配额锁再开数据库事务；与同账号画布写入、账号停用相反时序不死锁、
// 不重复消费授权/不重复扣费/不重复广播；审批决定输者不越权写终态。
func TestPaidApprovalLockOrderDualDB(t *testing.T) {
	for _, driver := range []string{lockOrderDualDBDriverPostgres} {
		driver := driver
		t.Run(driver, func(t *testing.T) {
			skipUnlessLockOrderDriver(t, driver)
			t.Run("approval-waits-quota-and-consumes-once", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				lf := newLockOrderApprovalFixture(t, store)
				f := lf.billingChainFixture
				card := stagePendingMediaPaymentWith(t, f, "call-approval-quota", "配额锁审批", 100)
				drainLockOrderInvalidates(lf.observer)

				release := holdStorageQuota(t, f.env, f.userID)
				quotaEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 1)
				done := make(chan error, 1)
				go func() {
					_, err := decideLockOrderApproval(f, card, "approve-"+card.Approval.ID)
					done <- err
				}()
				waitTestSignal(t, quotaEntered, "收费审批未推进到配额锁等待点")
				assertUserRowNotLocked(t, store, f.userID, "收费审批等待配额锁")
				select {
				case err := <-done:
					t.Fatalf("配额锁释放前收费审批不得完成: %v", err)
				default:
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 0 || orders != 0 || ledger != 0 {
					t.Fatalf("等待配额锁期间收费审批不得建单/扣费: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}
				if got := drainLockOrderInvalidates(lf.observer); got != 0 {
					t.Fatalf("等待配额锁期间不得广播: invalidates=%d", got)
				}
				if attempt := loadLockOrderAttempt(t, store, card.Intent.ID); attempt.State == "claimed" || attempt.State == "unconfirmed" || attempt.State == agentdto.AttemptStateRunning {
					t.Fatalf("等待配额锁期间不得消费授权: %+v", attempt)
				}
				account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(f.userID)
				if err != nil || account.ReservedMicrocredits != 0 || account.AvailableMicrocredits != 100_000_000 {
					t.Fatalf("等待配额锁期间余额变化: %+v err=%v", account, err)
				}

				release()
				if err := awaitTestError(t, done, "收费审批未完成"); err != nil {
					t.Fatalf("收费审批失败: %v", err)
				}
				tasks, orders, ledger = countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 {
					t.Fatalf("收费审批结果异常: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}
				if got := drainLockOrderInvalidates(lf.observer); got == 0 {
					t.Fatal("收费审批提交后应至少广播一次 invalidate")
				}
				assertLockOrderAccountState(t, store, f.userID, 99_000_000, 1_000_000)
				if attempt := loadLockOrderAttempt(t, store, card.Intent.ID); attempt.State != agentdto.AttemptStateRunning || !strings.Contains(attempt.Receipt, "taskId") {
					t.Fatalf("收费审批应消费授权并保留真实提交回执: %+v", attempt)
				}
				if approval := loadLockOrderApproval(t, store, card.Approval.ID); approval.State != "approved" {
					t.Fatalf("审批状态应为 approved: %+v", approval)
				}

				// 同键重放幂等：不新增任务/账单/流水/广播/预占。
				replayed, replayErr := decideLockOrderApproval(f, card, "approve-"+card.Approval.ID)
				if replayErr != nil || replayed.Approval.State != "approved" {
					t.Fatalf("同键重放应幂等返回当前批准: card=%+v err=%v", replayed, replayErr)
				}
				if got := drainLockOrderInvalidates(lf.observer); got != 0 {
					t.Fatalf("同键重放不得再次广播: %d", got)
				}
				// 异键竞争已决定审批必须冲突，不得二次执行。
				if _, conflictErr := decideLockOrderApproval(f, card, "approve-conflict-"+card.Approval.ID); conflictErr == nil {
					t.Fatal("同审批不同幂等键必须拒绝")
				}
				tasks, orders, ledger = countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || drainLockOrderInvalidates(lf.observer) != 0 {
					t.Fatalf("重放/异键重放产生重复副作用: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}

				// 并发同键批准：同一授权只能消费一次，只建一单、只扣一次、只广播一次。
				card2 := stagePendingMediaPaymentWith(t, f, "call-approval-same-key", "同键并发", 100)
				drainLockOrderInvalidates(lf.observer)
				const sameKey = "approve-same-key"
				var wg sync.WaitGroup
				start := make(chan struct{})
				errs := make(chan error, 8)
				for range 8 {
					wg.Add(1)
					go func() {
						defer wg.Done()
						<-start
						if _, err := decideLockOrderApproval(f, card2, sameKey); err != nil {
							errs <- err
						}
					}()
				}
				close(start)
				wg.Wait()
				close(errs)
				for err := range errs {
					t.Fatalf("并发同键批准应幂等成功: %v", err)
				}
				tasks, orders, ledger = countBillingRows(t, store, f.userID)
				if tasks != 2 || orders != 2 || ledger != 2 {
					t.Fatalf("并发同键批准后重复消费/建单: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}
				if got := drainLockOrderInvalidates(lf.observer); got == 0 {
					t.Fatal("并发同键批准后应广播 invalidate")
				}
				assertLockOrderAccountState(t, store, f.userID, 98_000_000, 2_000_000)
				if attempt := loadLockOrderAttempt(t, store, card2.Intent.ID); attempt.State != agentdto.AttemptStateRunning || !strings.Contains(attempt.Receipt, "taskId") {
					t.Fatalf("并发同键批准后授权回执被破坏: %+v", attempt)
				}

				// 并发异键批准：只有一个赢家，其余冲突，仅消费一次。
				card3 := stagePendingMediaPaymentWith(t, f, "call-approval-diff-key", "异键并发", 100)
				drainLockOrderInvalidates(lf.observer)
				var wg2 sync.WaitGroup
				start2 := make(chan struct{})
				var idempotent, conflicts atomic.Int32
				errCh := make(chan error, 8)
				for i := range 8 {
					i := i
					wg2.Add(1)
					go func() {
						defer wg2.Done()
						<-start2
						_, err := decideLockOrderApproval(f, card3, "approve-diff-key-"+string(rune('a'+i)))
						if err == nil {
							// 已批准卡在授权未消费前允许多个请求按当前决定幂等返回，但只能有一个真正执行/消费。
							idempotent.Add(1)
							return
						}
						var appErr *kernel.AppError
						if errors.As(err, &appErr) && appErr.Reason == "idempotency_key_conflict" {
							conflicts.Add(1)
							return
						}
						errCh <- err
					}()
				}
				close(start2)
				wg2.Wait()
				close(errCh)
				for err := range errCh {
					t.Fatalf("并发异键批准出现非冲突错误: %v", err)
				}
				if idempotent.Load()+conflicts.Load() != 8 || idempotent.Load() == 0 {
					t.Fatalf("并发异键批准结果异常: idempotent=%d conflicts=%d", idempotent.Load(), conflicts.Load())
				}
				tasks, orders, ledger = countBillingRows(t, store, f.userID)
				if tasks != 3 || orders != 3 || ledger != 3 {
					t.Fatalf("并发异键批准后重复消费/建单: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}
				if got := drainLockOrderInvalidates(lf.observer); got == 0 {
					t.Fatal("并发异键批准后应广播 invalidate")
				}
				assertLockOrderAccountState(t, store, f.userID, 97_000_000, 3_000_000)
			})

			t.Run("approval-and-canvas-write-opposite-ordering", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				lf := newLockOrderApprovalFixture(t, store)
				f := lf.billingChainFixture
				ctx := canvasTestContext(f.userID)
				const sibling1 = "canvas-lock-sibling-approval-a"
				const sibling2 = "canvas-lock-sibling-approval-b"
				for _, id := range []string{sibling1, sibling2} {
					if _, err := f.projects.ApplyCanvasOperations(ctx, id, canvassvc.CanvasOperationsRequest{
						MutationID: "create-" + id,
						Operations: []document.Operation{{Type: "create_canvas", ID: id, Patch: map[string]json.RawMessage{"title": json.RawMessage(`"锁序画布"`)}}},
					}); err != nil {
						t.Fatalf("create sibling canvas %s: %v", id, err)
					}
				}
				siblingSession, _, err := lf.hub.Open(ctx, f.userID, sibling1)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { siblingSession.Close() })
				drainLockOrderInvalidates(siblingSession)
				drainLockOrderInvalidates(lf.observer)

				// 方向 A：收费审批建单持配额锁并停在 tasks 写入，画布写入必须等待配额锁且不提前落库/广播。
				cardA := stagePendingMediaPaymentWith(t, f, "call-approval-canvas-a", "审批持锁", 100)
				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_approval_blocks_canvas"
				registerLockOrderCallback(t, store, callbackName, func(tx *gorm.DB) {
					if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "tasks" {
						return
					}
					once.Do(func() {
						close(entered)
						<-release
					})
				})
				approvalDone := make(chan error, 1)
				go func() {
					_, err := decideLockOrderApproval(f, cardA, "approve-"+cardA.Approval.ID)
					approvalDone <- err
				}()
				waitTestSignal(t, entered, "收费审批建单事务未进入 tasks 写入")
				canvasQuotaEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 1)
				canvasDone := make(chan error, 1)
				go func() {
					_, err := f.projects.ApplyCanvasOperations(ctx, sibling1, canvassvc.CanvasOperationsRequest{
						MutationID: "lock-approval-sibling-save-a", BaseRevision: 1,
						Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"审批后保存"`), BeforeValue: json.RawMessage(`"锁序画布"`)}},
					})
					canvasDone <- err
				}()
				waitTestSignal(t, canvasQuotaEntered, "画布写入未推进到配额锁等待点")
				select {
				case err := <-canvasDone:
					t.Fatalf("收费审批提交前画布写入不得提前完成: %v", err)
				default:
				}
				if got := drainLockOrderInvalidates(lf.observer); got != 0 {
					t.Fatalf("收费审批建单提交前不得广播: %d", got)
				}
				if got := drainLockOrderInvalidates(siblingSession); got != 0 {
					t.Fatalf("审批提交前等待的画布写入不得广播: %d", got)
				}
				meta, found, err := lockOrderCanvasMeta(store, f.userID, sibling1)
				if err != nil || !found || meta.Revision != 1 {
					t.Fatalf("等待配额锁期间画布写入不得落库: meta=%+v found=%v err=%v", meta, found, err)
				}
				armed.Store(false)
				close(release)
				if err := awaitTestError(t, approvalDone, "收费审批未完成"); err != nil {
					t.Fatalf("收费审批失败: %v", err)
				}
				if err := awaitTestError(t, canvasDone, "画布写入未完成（可能死锁）"); err != nil {
					t.Fatalf("画布写入失败: %v", err)
				}
				if got := drainLockOrderInvalidates(lf.observer); got == 0 {
					t.Fatal("收费审批提交后应广播 invalidate")
				}
				if got := drainLockOrderInvalidates(siblingSession); got != 1 {
					t.Fatalf("画布写入提交后应恰好广播一次: %d", got)
				}
				meta, found, err = lockOrderCanvasMeta(store, f.userID, sibling1)
				if err != nil || !found || meta.Revision != 2 {
					t.Fatalf("画布写入提交后 revision 应为 2: meta=%+v found=%v err=%v", meta, found, err)
				}

				// 方向 B：画布写入先持配额锁（提交前阻塞），收费审批必须等待提交后再建单，不死锁、不重复消费。
				sibling2Session, _, err := lf.hub.Open(ctx, f.userID, sibling2)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { sibling2Session.Close() })
				drainLockOrderInvalidates(sibling2Session)
				cardB := stagePendingMediaPaymentWith(t, f, "call-approval-canvas-b", "画布持锁", 100)
				drainLockOrderInvalidates(lf.observer)
				var canvasArmed atomic.Bool
				canvasArmed.Store(true)
				canvasEntered := make(chan struct{})
				canvasRelease := make(chan struct{})
				var canvasOnce sync.Once
				const canvasCallback = "test_lock_order_canvas_blocks_approval"
				registerLockOrderUpdateCallback(t, store, canvasCallback, func(tx *gorm.DB) {
					if !canvasArmed.Load() || tx.Statement == nil || tx.Statement.Table != "canvas_projects" {
						return
					}
					canvasOnce.Do(func() {
						close(canvasEntered)
						<-canvasRelease
					})
				})
				beforeTasks, beforeOrders, beforeLedger := countBillingRows(t, store, f.userID)
				saveDone := make(chan error, 1)
				go func() {
					_, err := f.projects.ApplyCanvasOperations(ctx, sibling2, canvassvc.CanvasOperationsRequest{
						MutationID: "lock-approval-sibling-save-b", BaseRevision: 1,
						Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"画布先提交"`), BeforeValue: json.RawMessage(`"锁序画布"`)}},
					})
					saveDone <- err
				}()
				waitTestSignal(t, canvasEntered, "画布写入未进入 canvas_projects 更新")
				approvalEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 1)
				approvalDoneB := make(chan error, 1)
				go func() {
					_, err := decideLockOrderApproval(f, cardB, "approve-"+cardB.Approval.ID)
					approvalDoneB <- err
				}()
				waitTestSignal(t, approvalEntered, "收费审批未推进到配额锁等待点")
				select {
				case err := <-approvalDoneB:
					t.Fatalf("画布写入提交前收费审批不得提前建单: %v", err)
				default:
				}
				tasksMid, ordersMid, ledgerMid := countBillingRows(t, store, f.userID)
				if tasksMid != beforeTasks || ordersMid != beforeOrders || ledgerMid != beforeLedger || drainLockOrderInvalidates(lf.observer) != 0 {
					t.Fatalf("画布写入提交前收费审批不得产生任务/账单/流水/广播: tasks=%d orders=%d ledger=%d", tasksMid, ordersMid, ledgerMid)
				}
				canvasArmed.Store(false)
				close(canvasRelease)
				if err := awaitTestError(t, saveDone, "画布写入未完成"); err != nil {
					t.Fatalf("画布写入失败: %v", err)
				}
				if err := awaitTestError(t, approvalDoneB, "收费审批未完成（可能死锁）"); err != nil {
					t.Fatalf("收费审批失败: %v", err)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != beforeTasks+1 || orders != beforeOrders+1 || ledger != beforeLedger+1 {
					t.Fatalf("画布提交后收费审批结果异常: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}
				if got := drainLockOrderInvalidates(lf.observer); got == 0 {
					t.Fatal("收费审批提交后应广播 invalidate")
				}
				if got := drainLockOrderInvalidates(sibling2Session); got != 1 {
					t.Fatalf("画布写入提交后应恰好广播一次: %d", got)
				}
				assertLockOrderAccountState(t, store, f.userID, 98_000_000, 2_000_000)
			})

			t.Run("paid-approval-first-blocks-deactivation-until-commit", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				lf := newLockOrderApprovalFixture(t, store)
				f := lf.billingChainFixture
				authSvc := newAuthApplication(store, usersapp.New(store, usersapp.Deps{}), lockOrderAuthHooks())
				admin, err := authSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
					Username: "lock-admin-approval-a", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
				}, "Secret12345!")
				if err != nil {
					t.Fatalf("create admin: %v", err)
				}
				card := stagePendingMediaPaymentWith(t, f, "call-approval-deact-a", "审批先于停用", 100)
				drainLockOrderInvalidates(lf.observer)

				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_approval_first_deact"
				registerLockOrderCallback(t, store, callbackName, func(tx *gorm.DB) {
					if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "tasks" {
						return
					}
					once.Do(func() {
						close(entered)
						<-release
					})
				})
				approvalDone := make(chan error, 1)
				go func() {
					_, err := decideLockOrderApproval(f, card, "approve-"+card.Approval.ID)
					approvalDone <- err
				}()
				waitTestSignal(t, entered, "收费审批未进入 tasks 写入")
				if got := drainLockOrderInvalidates(lf.observer); got != 0 {
					t.Fatalf("审批建单事务提交前不得广播: %d", got)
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
					t.Fatalf("收费审批建单提交前停用不得提前完成: %v", err)
				case <-time.After(180 * time.Millisecond):
				}
				account, foundAccount, err := userssvc.FindAuthAccountByID(store, f.userID)
				if err != nil || !foundAccount || account.Status != userssvc.AuthStatusActive {
					t.Fatalf("审批提交前账号不应已停用: %+v found=%v err=%v", account, foundAccount, err)
				}
				armed.Store(false)
				close(release)
				if err := awaitTestError(t, approvalDone, "收费审批未完成"); err != nil {
					t.Fatalf("收费审批失败: %v", err)
				}
				if err := awaitTestError(t, deactivateDone, "停用未完成（可能死锁）"); err != nil {
					t.Fatalf("deactivate: %v", err)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 {
					t.Fatalf("审批提交后结果异常: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}
				if got := drainLockOrderInvalidates(lf.observer); got == 0 {
					t.Fatal("审批提交后应广播 invalidate")
				}
				assertLockOrderAccountState(t, store, f.userID, 99_000_000, 1_000_000)
				if attempt := loadLockOrderAttempt(t, store, card.Intent.ID); attempt.State != agentdto.AttemptStateRunning {
					t.Fatalf("审批提交后授权应已消费并保留在途回执: %+v", attempt)
				}
				banned, ok, err := userssvc.FindAuthAccountByID(store, f.userID)
				if err != nil || !ok || banned.Status != userssvc.AuthStatusBan {
					t.Fatalf("停用应在审批提交后生效: %+v ok=%v err=%v", banned, ok, err)
				}
				// 停用生效后新的收费审批被拒绝，且无任何新增副作用。
				nextCard, err := f.agent.StagePlatformCall(canvasTestContext(f.userID), f.userID, agentdto.PlatformCall{
					ProjectID: f.canvasID, ConversationID: "conv-billing", Execution: "exec-billing", CallID: "call-after-ban",
					Name: "generate_image", Args: map[string]any{"prompt": "停用后拒绝", "sourceNodeIds": []any{}},
					Selection: agentdto.ModelSelection{ChannelID: f.channelID, ModelKey: f.modelKey}, Budget: 100,
				})
				var appErr *kernel.AppError
				if !errors.As(err, &appErr) || appErr.Reason != "account_disabled" {
					t.Fatalf("停用后的新收费提案必须拒绝: card=%+v err=%v", nextCard, err)
				}
				tasksAfter, ordersAfter, ledgerAfter := countBillingRows(t, store, f.userID)
				if tasksAfter != 1 || ordersAfter != 1 || ledgerAfter != 1 {
					t.Fatalf("停用后拒绝的提案不得新增副作用: tasks=%d orders=%d ledger=%d", tasksAfter, ordersAfter, ledgerAfter)
				}
			})

			t.Run("deactivation-first-blocks-paid-approval", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				lf := newLockOrderApprovalFixture(t, store)
				f := lf.billingChainFixture
				authSvc := newAuthApplication(store, usersapp.New(store, usersapp.Deps{}), lockOrderAuthHooks())
				admin, err := authSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
					Username: "lock-admin-approval-b", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
				}, "Secret12345!")
				if err != nil {
					t.Fatalf("create admin: %v", err)
				}
				card := stagePendingMediaPaymentWith(t, f, "call-approval-deact-b", "停用先于审批", 100)
				drainLockOrderInvalidates(lf.observer)
				accountBefore, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(f.userID)
				if err != nil {
					t.Fatal(err)
				}

				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_deact_first_approval"
				registerLockOrderUpdateCallback(t, store, callbackName, func(tx *gorm.DB) {
					if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "users" {
						return
					}
					once.Do(func() {
						close(entered)
						<-release
					})
				})
				deactivateDone := make(chan error, 1)
				go func() {
					_, err := authSvc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
						ID: f.userID, Username: "u-agent-billing", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
					}, "")
					deactivateDone <- err
				}()
				waitTestSignal(t, entered, "停用事务未进入 users 更新")

				approvalDone := make(chan error, 1)
				go func() {
					_, err := decideLockOrderApproval(f, card, "approve-"+card.Approval.ID)
					approvalDone <- err
				}()
				select {
				case err := <-approvalDone:
					t.Fatalf("停用事务提交前收费审批不得提前完成: %v", err)
				case <-time.After(200 * time.Millisecond):
				}
				armed.Store(false)
				close(release)
				if err := awaitTestError(t, deactivateDone, "停用事务未完成"); err != nil {
					t.Fatalf("deactivate: %v", err)
				}
				approvalErr := awaitTestError(t, approvalDone, "收费审批未完成")
				var appErr *kernel.AppError
				if approvalErr == nil || !errors.As(approvalErr, &appErr) || appErr.Reason != "account_disabled" {
					t.Fatalf("停用提交后的收费审批必须失败为 account_disabled, got %v", approvalErr)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 0 || orders != 0 || ledger != 0 {
					t.Fatalf("停用后审批不得留下任务/账单/流水: tasks=%d orders=%d ledger=%d", tasks, orders, ledger)
				}
				if got := drainLockOrderInvalidates(lf.observer); got != 0 {
					t.Fatalf("停用后失败的审批不得广播: %d", got)
				}
				accountAfter, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(f.userID)
				if err != nil {
					t.Fatal(err)
				}
				if accountAfter.AvailableMicrocredits != accountBefore.AvailableMicrocredits || accountAfter.ReservedMicrocredits != accountBefore.ReservedMicrocredits {
					t.Fatalf("停用后审批不得预占余额: before=%+v after=%+v", accountBefore, accountAfter)
				}
				if attempt := loadLockOrderAttempt(t, store, card.Intent.ID); attempt.State == "claimed" || attempt.State == "unconfirmed" || attempt.State == agentdto.AttemptStateRunning {
					t.Fatalf("停用后审批不得消费授权: %+v", attempt)
				}
				if approval := loadLockOrderApproval(t, store, card.Approval.ID); approval.State != "invalidated" {
					t.Fatalf("停用后审批应收敛为 invalidated: %+v", approval)
				}
				banned, ok, err := userssvc.FindAuthAccountByID(store, f.userID)
				if err != nil || !ok || banned.Status != userssvc.AuthStatusBan {
					t.Fatalf("账号应已停用: %+v ok=%v err=%v", banned, ok, err)
				}
			})
		})
	}
}
