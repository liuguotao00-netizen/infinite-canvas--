package bootstrap

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	billingsvc "mfncanvas/internal/modules/billing/service"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentgateway "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
)

const lockOrderDualDBDriverPostgres = "postgres"

func skipUnlessLockOrderDriver(_ *testing.T, _ string) {}

func openLockOrderPostgresStore(t *testing.T) *gorm.DB {
	t.Helper()
	return openTestStore(t)
}

func openLockOrderStore(t *testing.T, _ string) *gorm.DB {
	t.Helper()
	return openTestStore(t)
}

func paymentrepositoryGetOrder(store *gorm.DB, orderID string) (paymentmodel.PaymentOrder, error) {
	var order paymentmodel.PaymentOrder
	err := store.Where("id = ?", orderID).First(&order).Error
	return order, err
}

// assertUserRowNotLocked 探针断言同账号用户行尚未被等待配额锁的联合写入事务锁定：
// 若建单/写入先开启数据库事务并锁用户行再等配额锁，探针会超时；修复后配额锁在事务外先获取，探针应成功。
func assertUserRowNotLocked(t *testing.T, store *gorm.DB, userID, label string) {
	t.Helper()
	probe := make(chan error, 1)
	go func() {
		probe <- store.Transaction(func(tx *gorm.DB) error {
			return tx.Exec("UPDATE users SET updated_at = updated_at WHERE id = ?", userID).Error
		})
	}()
	select {
	case err := <-probe:
		if err != nil {
			t.Fatalf("%s: 用户行探针失败: %v", label, err)
		}
	case <-time.After(1200 * time.Millisecond):
		t.Fatalf("%s: 在等待存储配额锁前已开启数据库事务/持有用户行锁（锁顺序反转）", label)
	}
}

func TestDeactivationAndPaidTaskCreationOppositeOrdering(t *testing.T) {
	t.Run("postgres", func(t *testing.T) {
		runDeactivationAndPaidTaskCreationOppositeOrdering(t, func(t *testing.T) *billingChainFixture {
			return newBillingChainFixtureOnStore(t, openLockOrderPostgresStore(t), 1_000_000)
		})
	})
}

// TestLockOrderContractDualDB 在真实 PostgreSQL 上使用可控屏障验证跨模块联合写入的实际锁顺序：
// 存储配额锁（进程内）必须最外层先于数据库事务；数据库锁逆时针/相反时序竞争不死锁、不提前广播；
// 支付履约与任务终态均在锁任务/账单前先锁用户行/算力账户。
func TestLockOrderContractDualDB(t *testing.T) {
	for _, driver := range []string{lockOrderDualDBDriverPostgres} {
		driver := driver
		t.Run(driver, func(t *testing.T) {
			skipUnlessLockOrderDriver(t, driver)
			t.Run("paid-task-waits-quota-before-db-transaction", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				staged := stageApprovedMediaPayment(t, f)
				release := holdStorageQuota(t, f.env, f.userID)
				quotaEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 1)
				var broadcasts atomic.Int32
				done := make(chan error, 1)
				go func() {
					_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
					done <- err
				}()
				waitTestSignal(t, quotaEntered, "收费建单未推进到配额锁等待点")
				assertUserRowNotLocked(t, store, f.userID, "收费建单等待配额锁")
				select {
				case err := <-done:
					t.Fatalf("配额锁释放前建单不得完成: %v", err)
				default:
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 0 || orders != 0 || ledger != 0 || broadcasts.Load() != 0 {
					t.Fatalf("等待配额锁期间不得产生副作用 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
				release()
				if err := awaitTestError(t, done, "收费建单未完成"); err != nil {
					t.Fatalf("quota release create task: %v", err)
				}
				tasks, orders, ledger = countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || broadcasts.Load() != 1 {
					t.Fatalf("建单提交结果异常 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
			})

			t.Run("canvas-and-task-both-wait-quota-without-db-transaction", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				projects := testProjectsForEnv(f.env)
				ctx := canvasTestContext(f.userID)
				if _, err := projects.ApplyCanvasOperations(ctx, "canvas-lock-sibling-a", canvassvc.CanvasOperationsRequest{
					MutationID: "lock-order-sibling-create-a",
					Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-lock-sibling-a", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"锁序画布"`)}}},
				}); err != nil {
					t.Fatalf("create sibling canvas: %v", err)
				}
				staged := stageApprovedMediaPayment(t, f)
				release := holdStorageQuota(t, f.env, f.userID)
				quotaEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 2)
				canvasDone := make(chan error, 1)
				go func() {
					_, err := projects.ApplyCanvasOperations(ctx, "canvas-lock-sibling-a", canvassvc.CanvasOperationsRequest{
						MutationID: "lock-order-dual-title", BaseRevision: 1,
						Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"锁序新标题"`), BeforeValue: json.RawMessage(`"锁序画布"`)}},
					})
					canvasDone <- err
				}()
				var broadcasts atomic.Int32
				taskDone := make(chan error, 1)
				go func() {
					_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
					taskDone <- err
				}()
				waitTestSignal(t, quotaEntered, "画布/建单第一个协程未推进到配额锁等待点")
				waitTestSignal(t, quotaEntered, "画布/建单第二个协程未推进到配额锁等待点")
				assertUserRowNotLocked(t, store, f.userID, "画布与建单等待配额锁")
				select {
				case err := <-canvasDone:
					t.Fatalf("配额锁释放前画布写入不得完成: %v", err)
				case err := <-taskDone:
					t.Fatalf("配额锁释放前建单不得完成: %v", err)
				default:
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 0 || orders != 0 || ledger != 0 || broadcasts.Load() != 0 {
					t.Fatalf("等待配额锁期间存在副作用 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
				release()
				if err := awaitTestError(t, canvasDone, "画布写入未完成"); err != nil {
					t.Fatalf("canvas write: %v", err)
				}
				if err := awaitTestError(t, taskDone, "建单未完成"); err != nil {
					t.Fatalf("create task: %v", err)
				}
				tasks, orders, ledger = countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || broadcasts.Load() != 1 {
					t.Fatalf("提交后结果异常 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
			})

			t.Run("blocked-task-creation-holds-quota-until-commit-before-canvas-and-broadcast", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				projects := testProjectsForEnv(f.env)
				ctx := canvasTestContext(f.userID)
				if _, err := projects.ApplyCanvasOperations(ctx, "canvas-lock-sibling-b", canvassvc.CanvasOperationsRequest{
					MutationID: "lock-order-sibling-create-b",
					Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-lock-sibling-b", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"锁序画布"`)}}},
				}); err != nil {
					t.Fatalf("create sibling canvas: %v", err)
				}
				staged := stageApprovedMediaPayment(t, f)
				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				releaseBlock := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_block_task_commit"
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
				canvasEntered := watchStorageQuotaAcquire(t, f.env, f.userID, 1)
				canvasDone := make(chan error, 1)
				go func() {
					_, err := projects.ApplyCanvasOperations(ctx, "canvas-lock-sibling-b", canvassvc.CanvasOperationsRequest{
						MutationID: "lock-order-dual-blocked-title", BaseRevision: 1,
						Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"提交后标题"`), BeforeValue: json.RawMessage(`"锁序画布"`)}},
					})
					canvasDone <- err
				}()
				waitTestSignal(t, canvasEntered, "画布写入未推进到配额锁等待点")
				select {
				case err := <-canvasDone:
					t.Fatalf("建单事务未提交前画布写入不得完成（应等待最外层配额锁）: %v", err)
				default:
				}
				if broadcasts.Load() != 0 {
					t.Fatalf("建单事务提交前不得广播: broadcasts=%d", broadcasts.Load())
				}
				armed.Store(false)
				close(releaseBlock)
				if err := awaitTestError(t, taskDone, "建单未完成"); err != nil {
					t.Fatalf("blocked create task: %v", err)
				}
				if err := awaitTestError(t, canvasDone, "画布写入未完成"); err != nil {
					t.Fatalf("canvas write after commit: %v", err)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || broadcasts.Load() != 1 {
					t.Fatalf("提交后结果异常 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
			})

			t.Run("payment-fulfill-locks-user-and-credit-before-payment-order", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				now := time.Now().UTC().Format(time.RFC3339)
				user := usersmodel.User{ID: "u-pay-order-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8], Username: "pay-order-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now}
				if err := store.Create(&user).Error; err != nil {
					t.Fatal(err)
				}
				merchant := "mch-pay-order-" + user.ID
				order := paymentmodel.PaymentOrder{
					ID: "po-" + user.ID, UserID: user.ID, MerchantOrderNo: merchant, ProviderID: "alipay-page-pay",
					Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits,
					ProductID: "prod-1", ProductName: "测试算力包", ProductSnapshotAt: now,
					Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY",
					CreditsMicrocredits: 1_000_000, IdempotencyKey: user.ID, CreatedAt: now, UpdatedAt: now,
				}
				if err := store.Create(&order).Error; err != nil {
					t.Fatal(err)
				}
				var mu sync.Mutex
				var orderTables []string
				seen := map[string]bool{}
				record := func(table string) {
					switch table {
					case "users", "credit_accounts", "payment_orders":
					default:
						return
					}
					mu.Lock()
					defer mu.Unlock()
					if !seen[table] {
						seen[table] = true
						orderTables = append(orderTables, table)
					}
				}
				const queryCallback = "test_lock_order_fulfill_query_tables"
				if err := store.Callback().Query().After("gorm:query").Register(queryCallback, func(tx *gorm.DB) {
					if tx.Statement != nil {
						if _, locking := tx.Statement.Clauses["FOR"]; locking {
							record(tx.Statement.Table)
						}
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = store.Callback().Query().Remove(queryCallback) })
				if err := paymentgateway.FulfillPaymentOrder(store, merchant, "trade-"+user.ID, "notify:lock", now); err != nil {
					t.Fatalf("fulfill order: %v", err)
				}
				_ = store.Callback().Query().Remove(queryCallback)
				index := func(table string) int {
					for i, item := range orderTables {
						if item == table {
							return i
						}
					}
					return -1
				}
				usersIdx, creditIdx, orderIdx := index("users"), index("credit_accounts"), index("payment_orders")
				if usersIdx < 0 || creditIdx < 0 || orderIdx < 0 || usersIdx > orderIdx || creditIdx > orderIdx {
					t.Fatalf("支付履约锁序必须为用户行/算力账户先于支付订单，实际顺序=%v", orderTables)
				}
				storedOrder, err := paymentrepositoryGetOrder(store, order.ID)
				if err != nil || storedOrder.Status != paymentdto.PaymentOrderStatusCredited {
					t.Fatalf("order=%+v err=%v", storedOrder, err)
				}
				var ledgerCount int64
				if err := store.Model(&billingmodel.CreditLedgerEntry{}).Where("payment_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil || ledgerCount != 1 {
					t.Fatalf("payment ledger=%d err=%v", ledgerCount, err)
				}
			})

			t.Run("payment-fulfill-and-paid-task-creation-concurrent", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				staged := stageApprovedMediaPayment(t, f)
				now := time.Now().UTC().Format(time.RFC3339)
				merchant := "mch-pay-task-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
				paymentOrder := paymentmodel.PaymentOrder{
					ID: "po-task-" + merchant, UserID: f.userID, MerchantOrderNo: merchant, ProviderID: "alipay-page-pay",
					Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits,
					ProductID: "prod-1", ProductName: "测试算力包", ProductSnapshotAt: now,
					Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY",
					CreditsMicrocredits: 2_000_000, IdempotencyKey: merchant, CreatedAt: now, UpdatedAt: now,
				}
				if err := store.Create(&paymentOrder).Error; err != nil {
					t.Fatal(err)
				}
				start := make(chan struct{})
				var broadcasts atomic.Int32
				fulfillDone := make(chan error, 1)
				taskDone := make(chan error, 1)
				go func() {
					<-start
					fulfillDone <- paymentgateway.FulfillPaymentOrder(store, merchant, "trade-"+merchant, "notify:concurrent", now)
				}()
				go func() {
					<-start
					_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { broadcasts.Add(1) })
					taskDone <- err
				}()
				close(start)
				if err := awaitTestError(t, fulfillDone, "支付履约未完成（可能死锁）"); err != nil {
					t.Fatalf("fulfill: %v", err)
				}
				if err := awaitTestError(t, taskDone, "建单未完成（可能死锁）"); err != nil {
					t.Fatalf("create task: %v", err)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || broadcasts.Load() != 1 {
					t.Fatalf("并发后业务结果异常 tasks=%d orders=%d ledger=%d broadcasts=%d", tasks, orders, ledger, broadcasts.Load())
				}
				account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(f.userID)
				if err != nil {
					t.Fatal(err)
				}
				if account.AvailableMicrocredits != 101_000_000 || account.ReservedMicrocredits != 1_000_000 {
					t.Fatalf("并发后算力余额异常 available=%d reserved=%d", account.AvailableMicrocredits, account.ReservedMicrocredits)
				}
			})

			t.Run("task-terminal-locks-credit-before-task-and-billing-order", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				env := newBootstrapTestEnv(t, store)
				userID := "u-term-order-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
				order := billingdto.BillingOrder{
					ID: "bo-term-" + userID, UserID: userID, IdempotencyKey: "term-" + userID, RequestHash: "term-" + userID,
					ModelKey: "m", Capability: "image", BillingMode: billingdto.BillingModeFixedRequest,
					UnitPriceMicrocredits: 1000, ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
					Status: billingdto.BillingStatusReserved, BillingAccountID: billingdto.PersonalAccountID(userID), MultiplierBasisPoints: 10_000,
				}
				if _, err := billingrepository.NewStore(store).AddPoolAvailable(userID, billingdto.CreditPoolGeneral, 2000); err != nil {
					t.Fatal(err)
				}
				savedOrder, err := billingrepository.NewStore(store).ReserveBillingOrder(&order)
				if err != nil {
					t.Fatal(err)
				}
				task := generationdto.Task{
					ID: "task-term-" + userID, UserID: userID, IdempotencyKey: "task-term-" + userID, RequestHash: "task-term-" + userID,
					Type: "canvas_image", Status: "running", BillingOrderID: savedOrder.ID, RouteRun: 1,
				}
				if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
					t.Fatal(err)
				}
				var mu sync.Mutex
				var tables []string
				seen := map[string]bool{}
				record := func(table string) {
					switch table {
					case "credit_accounts", "tasks", "billing_orders":
					default:
						return
					}
					mu.Lock()
					defer mu.Unlock()
					if !seen[table] {
						seen[table] = true
						tables = append(tables, table)
					}
				}
				const queryCallback = "test_lock_order_terminal_query_tables"
				const updateCallback = "test_lock_order_terminal_update_tables"
				if err := store.Callback().Query().After("gorm:query").Register(queryCallback, func(tx *gorm.DB) {
					if tx.Statement != nil {
						if _, locking := tx.Statement.Clauses["FOR"]; locking {
							record(tx.Statement.Table)
						}
					}
				}); err != nil {
					t.Fatal(err)
				}
				if err := store.Callback().Update().After("gorm:update").Register(updateCallback, func(tx *gorm.DB) {
					if tx.Statement != nil {
						record(tx.Statement.Table)
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					_ = store.Callback().Query().Remove(queryCallback)
					_ = store.Callback().Update().Remove(updateCallback)
				})
				evidence := billingdto.SettlementEvidence{TaskType: "canvas_image", SubmissionOutcome: billingdto.SubmissionOutcomeAccepted}
				txErr := store.Transaction(func(tx *gorm.DB) error {
					if err := billingsvc.LockTaskSettlementAccountInTx(tx, savedOrder.ID); err != nil {
						return err
					}
					if err := tx.Model(&generationmodel.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
						"status": "failed", "settlement_evidence_json": billingdto.EncodeSettlementEvidence(evidence),
					}).Error; err != nil {
						return err
					}
					return env.settlement.FinalizeTaskOutcomeInTx(tx, savedOrder.ID, billingdto.TaskSettlementOutcome{
						Status: billingdto.TaskOutcomeFailed, Reason: "锁序测试", Review: true, Evidence: evidence,
					})
				})
				if txErr != nil {
					t.Fatalf("task terminal tx: %v", txErr)
				}
				_ = store.Callback().Query().Remove(queryCallback)
				_ = store.Callback().Update().Remove(updateCallback)
				index := func(table string) int {
					for i, item := range tables {
						if item == table {
							return i
						}
					}
					return -1
				}
				creditIdx, taskIdx, orderIdx := index("credit_accounts"), index("tasks"), index("billing_orders")
				if creditIdx < 0 || taskIdx < 0 || orderIdx < 0 || creditIdx > taskIdx || taskIdx > orderIdx {
					t.Fatalf("任务终态锁序必须为算力账户→任务→账单，实际顺序=%v", tables)
				}
				storedOrder, _ := billingrepository.NewStore(store).GetBillingOrder(savedOrder.ID)
				if storedOrder == nil || storedOrder.Status != billingdto.BillingStatusUncertain {
					t.Fatalf("terminal order=%+v", storedOrder)
				}
			})
		})
	}
}
