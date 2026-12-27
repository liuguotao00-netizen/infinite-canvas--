package bootstrap

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	generationmodel "mfncanvas/internal/modules/generation/model"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func routeSwitchCreditAccountBalance(t *testing.T, store *gorm.DB, userID string) (available, reserved int64) {
	t.Helper()
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(userID)
	if err != nil {
		t.Fatal(err)
	}
	return account.AvailableMicrocredits, account.ReservedMicrocredits
}

func routeSwitchRouteAttemptCount(t *testing.T, store *gorm.DB, taskID string) int64 {
	t.Helper()
	var count int64
	if err := store.Model(&generationmodel.RouteAttempt{}).Where("task_id = ?", taskID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

// routeSwitchLockRecorder 记录事务内真实执行的 FOR UPDATE 锁定查询与写入表首次出现顺序。
type routeSwitchLockRecorder struct {
	mu     sync.Mutex
	tables []string
	seen   map[string]bool
}

func newRouteSwitchLockRecorder() *routeSwitchLockRecorder {
	return &routeSwitchLockRecorder{seen: map[string]bool{}}
}

func (r *routeSwitchLockRecorder) record(table string) {
	switch table {
	case "users", "credit_accounts", "tasks", "billing_orders":
	default:
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen[table] {
		return
	}
	r.seen[table] = true
	r.tables = append(r.tables, table)
}

func (r *routeSwitchLockRecorder) index(table string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, item := range r.tables {
		if item == table {
			return i
		}
	}
	return -1
}

func (r *routeSwitchLockRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.tables...)
}

func registerRouteSwitchLockRecorder(t *testing.T, store *gorm.DB, name string) (*routeSwitchLockRecorder, func()) {
	t.Helper()
	recorder := newRouteSwitchLockRecorder()
	queryName := "test_rsw_lock_query_" + name
	updateName := "test_rsw_lock_update_" + name
	if err := store.Callback().Query().After("gorm:query").Register(queryName, func(tx *gorm.DB) {
		if tx.Statement == nil {
			return
		}
		if _, locking := tx.Statement.Clauses["FOR"]; locking {
			recorder.record(tx.Statement.Table)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Callback().Update().After("gorm:update").Register(updateName, func(tx *gorm.DB) {
		if tx.Statement != nil {
			recorder.record(tx.Statement.Table)
		}
	}); err != nil {
		t.Fatal(err)
	}
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			_ = store.Callback().Query().Remove(queryName)
			_ = store.Callback().Update().Remove(updateName)
		})
	}
	t.Cleanup(stop)
	return recorder, stop
}

// TestSyncRouteSwitchLockOrderContractDualDB 在真实 PostgreSQL 隔离 schema 上验证同步自动切线锁序屏障：
//   - 自动切线事务严格遵守 users → credit_accounts → tasks → billing_orders 锁序；
//   - 降价同步切线只释放多余预占一次并保留原授权上限；
//   - 超原 ChargeLimit 备线直接终止切线并保留原失败退款，绝不暂停；
//   - 账号停用后同步切线被 users 行锁串行拒绝（fail-closed）且不改账单。
func TestSyncRouteSwitchLockOrderContractDualDB(t *testing.T) {
	for _, driver := range []string{lockOrderDualDBDriverPostgres} {
		driver := driver
		t.Run(driver, func(t *testing.T) {
			skipUnlessLockOrderDriver(t, driver)

			t.Run("reverse-sync-switch-lock-order-and-single-release", func(t *testing.T) {
				f := newLogicalPricingFixtureOnStore(t, openLockOrderStore(t, driver))
				reverse := f.createLogicalModel(t, "rsw-lock-reverse", "channel", 0, 50, 100)
				created := f.createTask(t, reverse.ID, "rsw-lock-reverse-task")
				initialTask, initialOrder := f.orderForTask(t, created.Task.ID)
				if initialTask.RouteID != reverse.Routes[0].ID || initialOrder.ChannelID != f.channelB ||
					initialOrder.AmountMicrocredits != 12_000_000 || initialOrder.ReservedAmountMicrocredits != 12_000_000 {
					t.Fatalf("反向切线初始状态异常: task=%#v order=%#v", initialTask, initialOrder)
				}
				if err := f.env.store.Model(&channelsmodel.ChannelModel{}).
					Where("channel_id = ? AND model_key = ?", f.channelB, f.modelKeyB).Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
				f.env.channels.InvalidateCatalog()

				recorder, stopRecorder := registerRouteSwitchLockRecorder(t, f.env.store, "sync_reverse")
				f.runWorkerUntil(t, 20*time.Second, func() bool {
					latest, _ := f.orderForTask(t, created.Task.ID)
					return latest.Status == taskstate.TaskStatusSucceeded
				})
				stopRecorder()

				usersIdx, accountIdx, taskIdx, orderIdx := recorder.index("users"), recorder.index("credit_accounts"), recorder.index("tasks"), recorder.index("billing_orders")
				if usersIdx < 0 || accountIdx < 0 || taskIdx < 0 || orderIdx < 0 || usersIdx > accountIdx {
					t.Fatalf("同步切线锁序必须先 users 后 credit_accounts，实际=%v", recorder.snapshot())
				}

				finalTask, finalOrder := f.orderForTask(t, created.Task.ID)
				if finalTask.RouteID != reverse.Routes[1].ID || finalOrder.ChannelID != f.channelA ||
					finalOrder.ModelKey != f.modelKeyA || finalOrder.AmountMicrocredits != 8_000_000 ||
					finalOrder.ActualAmountMicrocredits != 8_000_000 || finalOrder.ReservedAmountMicrocredits != 8_000_000 ||
					finalOrder.CostPricing.UnitPriceMicrocredits != 5_000_000 ||
					finalOrder.ChargeLimitMicrocredits != 12_000_000 || finalOrder.AuthorizedHoldLimitMicrocredits != 12_000_000 ||
					finalOrder.Status != billingdto.BillingStatusSettled {
					t.Fatalf("反向切线释放后任务/账单异常: task=%#v order=%#v", finalTask, finalOrder)
				}
				if f.ledgerCount(t, finalOrder.ID, billingdto.CreditLedgerRefund, -4_000_000) != 1 ||
					f.ledgerCount(t, finalOrder.ID, billingdto.CreditLedgerRefund, 0) != 1 {
					t.Fatalf("反向切线必须只释放多余预占一次")
				}
				if routeSwitchRouteAttemptCount(t, f.env.store, finalTask.ID) != 1 {
					t.Fatalf("应记录 1 条原线路失败尝试")
				}
				available, reserved := routeSwitchCreditAccountBalance(t, f.env.store, f.userID)
				if available != 92_000_000 || reserved != 0 {
					t.Fatalf("反向切线结算后账户异常: available=%d reserved=%d", available, reserved)
				}
			})

			t.Run("over-charge-limit-fails-fast-and-refunds-without-pause", func(t *testing.T) {
				f := newLogicalPricingFixtureOnStore(t, openLockOrderStore(t, driver))
				channel := f.createLogicalModel(t, "rsw-lock-overcap", "channel", 0, 100, 50)
				created := f.createTask(t, channel.ID, "rsw-lock-overcap-task")
				if err := f.env.store.Model(&channelsmodel.ChannelModel{}).
					Where("channel_id = ? AND model_key = ?", f.channelA, f.modelKeyA).Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
				f.env.channels.InvalidateCatalog()
				f.runWorkerUntil(t, 20*time.Second, func() bool {
					latest, _ := f.orderForTask(t, created.Task.ID)
					return latest.Status == taskstate.TaskStatusFailed
				})
				finalTask, finalOrder := f.orderForTask(t, created.Task.ID)
				if finalTask.RouteID != channel.Routes[0].ID || finalOrder.ChannelID != f.channelA ||
					finalOrder.Status != billingdto.BillingStatusRefunded || finalOrder.RefundedAmountMicrocredits != 8_000_000 {
					t.Fatalf("超限终止切线应保留原失败并全额退款: task=%#v order=%#v", finalTask, finalOrder)
				}
				available, reserved := routeSwitchCreditAccountBalance(t, f.env.store, f.userID)
				if available != 100_000_000 || reserved != 0 {
					t.Fatalf("超限退款后账户异常: available=%d reserved=%d", available, reserved)
				}
			})

			t.Run("deactivated-user-blocks-sync-route-switch", func(t *testing.T) {
				f := newLogicalPricingFixtureOnStore(t, openLockOrderStore(t, driver))
				unified := f.createLogicalModel(t, "rsw-lock-deact", "unified", 10_000_000, 100, 50)
				created := f.createTask(t, unified.ID, "rsw-lock-deact-task")
				authSvc := newAuthApplication(f.env.store, usersapp.New(f.env.store, usersapp.Deps{}), lockOrderAuthHooks())
				admin, err := authSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
					Username: "rsw-lock-admin-sync", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
				}, "Secret12345!")
				if err != nil {
					t.Fatalf("create admin: %v", err)
				}
				if _, err := authSvc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
					ID: f.userID, Username: "lp-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
				}, ""); err != nil {
					t.Fatalf("ban user: %v", err)
				}
				if err := f.env.store.Model(&channelsmodel.ChannelModel{}).
					Where("channel_id = ? AND model_key = ?", f.channelA, f.modelKeyA).Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
				f.env.channels.InvalidateCatalog()
				f.runWorkerUntil(t, 20*time.Second, func() bool {
					latest, _ := f.orderForTask(t, created.Task.ID)
					return latest.Status == taskstate.TaskStatusFailed
				})
				finalTask, finalOrder := f.orderForTask(t, created.Task.ID)
				if finalTask.RouteID != unified.Routes[0].ID || !strings.Contains(finalTask.Error, "禁用") ||
					finalOrder.Status != billingdto.BillingStatusRefunded {
					t.Fatalf("停用账号不得切线且应按原未提交退款: task=%#v order=%#v", finalTask, finalOrder)
				}
			})
		})
	}
}
