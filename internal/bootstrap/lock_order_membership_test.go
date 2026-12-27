package bootstrap

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentgateway "mfncanvas/internal/modules/payment/service/gateway"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	userssvc "mfncanvas/internal/modules/users/service"
)

const membershipLockOrderSnapshot = "2026-12-01T00:00:00Z"

func createLockOrderMembershipUser(t *testing.T, store *gorm.DB, userID, username string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{
		ID: userID, Username: username, Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive,
		UserGroup: usersdto.DefaultUserGroupCode, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&user).Error; err != nil {
		t.Fatalf("create membership test user: %v", err)
	}
	if _, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(userID); err != nil {
		t.Fatalf("create membership test credit account: %v", err)
	}
}

func createLockOrderMembershipProduct(t *testing.T, store *gorm.DB, productID string) billingmodel.TopupProduct {
	t.Helper()
	vipGroup := usersmodel.UserGroup{
		ID:                       "ug-vip",
		Code:                     "vip",
		Name:                     "VIP 会员",
		BadgeLabel:               "VIP",
		BadgeStyle:               "vip",
		SortOrder:                10,
		RatioBasisPoints:         10000,
		PointsPerUSDMicrocredits: 0,
		PointsPerCNYMicrocredits: 0,
		AllChannels:              true,
		CreatedAt:                membershipLockOrderSnapshot,
		UpdatedAt:                membershipLockOrderSnapshot,
	}
	if err := store.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "code"}}, DoNothing: true}).Create(&vipGroup).Error; err != nil {
		t.Fatalf("seed vip user group: %v", err)
	}
	product := billingmodel.TopupProduct{
		ID: productID, Name: "会员月卡", Kind: billingdto.TopupProductKindMembership,
		Enabled: true, Currency: "CNY", AmountFen: 100, MembershipDays: 30, MembershipGroup: "vip",
		CreditsMicrocredits: 1_000_000, SaleStrategy: billingdto.TopupSaleStrategyUnlimited,
		CreatedAt: membershipLockOrderSnapshot, UpdatedAt: membershipLockOrderSnapshot,
	}
	if err := store.Create(&product).Error; err != nil {
		t.Fatalf("create membership product: %v", err)
	}
	return product
}

func createLockOrderMembershipOrder(t *testing.T, store *gorm.DB, userID, orderID, merchant, productID, createdAt string) paymentmodel.PaymentOrder {
	t.Helper()
	order := paymentmodel.PaymentOrder{
		ID: orderID, UserID: userID, IdempotencyKey: "idem-" + orderID, MerchantOrderNo: merchant,
		ProviderID: "alipay-page-pay",
		ProductID:  productID, ProductName: "会员月卡", ProductKind: paymentdto.ProductKindMembership,
		ProductSnapshotAt: membershipLockOrderSnapshot, MembershipDays: 30, MembershipGroup: "vip",
		CreditsMicrocredits: 1_000_000,
		AmountFen:           100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusPending, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatalf("create membership order %s: %v", orderID, err)
	}
	return order
}

func countLockOrderMembershipBonusLedger(t *testing.T, store *gorm.DB, userID string) int64 {
	t.Helper()
	var count int64
	if err := store.Model(&billingmodel.CreditLedgerEntry{}).
		Where("user_id = ? AND type = ?", userID, billingdto.CreditLedgerMembershipBonus).Count(&count).Error; err != nil {
		t.Fatalf("count membership bonus ledger: %v", err)
	}
	return count
}

func loadLockOrderMembershipOrder(t *testing.T, store *gorm.DB, orderID string) paymentmodel.PaymentOrder {
	t.Helper()
	order, err := paymentrepositoryGetOrder(store, orderID)
	if err != nil {
		t.Fatalf("read membership order %s: %v", orderID, err)
	}
	return order
}

// TestMembershipFulfillLockOrderDualDB 在 SQLite 与 PostgreSQL 上验证会员支付履约：
// 锁顺序为 用户行 → 算力账户 → 支付订单 → 会员权益/赠送账本；并发续期不重叠；
// 与收费建单/账号停用的相反时序均不死锁、不重复发放，真实支付不因并发建单或停用丢失权益。
func TestMembershipFulfillLockOrderDualDB(t *testing.T) {
	for _, driver := range []string{lockOrderDualDBDriverPostgres} {
		driver := driver
		t.Run(driver, func(t *testing.T) {
			skipUnlessLockOrderDriver(t, driver)
			t.Run("membership-fulfill-locks-user-and-credit-before-order-and-grants-once", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
				baseStr := base.Format(time.RFC3339)
				const userID = "u-membership-lock-order"
				createLockOrderMembershipUser(t, store, userID, "membership-lock-order")
				createLockOrderMembershipProduct(t, store, "membership-lock-30d")
				order := createLockOrderMembershipOrder(t, store, userID, "po-membership-lock", "mch-membership-lock", "membership-lock-30d", baseStr)

				var mu sync.Mutex
				var tableOrder []string
				seen := map[string]bool{}
				record := func(table string) {
					switch table {
					case "users", "credit_accounts", "payment_orders", "credit_ledger_entries":
					default:
						return
					}
					mu.Lock()
					defer mu.Unlock()
					if !seen[table] {
						seen[table] = true
						tableOrder = append(tableOrder, table)
					}
				}
				const lockQueryCallback = "test_lock_order_membership_query_tables"
				const updateCallback = "test_lock_order_membership_update_tables"
				const createCallback = "test_lock_order_membership_create_tables"
				if err := store.Callback().Query().After("gorm:query").Register(lockQueryCallback, func(tx *gorm.DB) {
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
				if err := store.Callback().Create().After("gorm:create").Register(createCallback, func(tx *gorm.DB) {
					if tx.Statement != nil {
						record(tx.Statement.Table)
					}
				}); err != nil {
					t.Fatal(err)
				}
				if err := paymentgateway.FulfillPaymentOrder(store, order.MerchantOrderNo, "trade-membership-lock", "notify:membership-lock", baseStr); err != nil {
					t.Fatalf("fulfill membership order: %v", err)
				}
				_ = store.Callback().Query().Remove(lockQueryCallback)
				_ = store.Callback().Update().Remove(updateCallback)
				_ = store.Callback().Create().Remove(createCallback)
				index := func(table string) int {
					for i, item := range tableOrder {
						if item == table {
							return i
						}
					}
					return -1
				}
				usersIdx, creditIdx, orderIdx, ledgerIdx := index("users"), index("credit_accounts"), index("payment_orders"), index("credit_ledger_entries")
				if usersIdx < 0 || creditIdx < 0 || orderIdx < 0 || ledgerIdx < 0 {
					t.Fatalf("会员履约缺少锁/写入记录: %v", tableOrder)
				}
				if usersIdx > orderIdx || creditIdx > orderIdx {
					t.Fatalf("会员履约锁序必须为 用户行/算力账户 → 支付订单，实际=%v", tableOrder)
				}
				if creditIdx > ledgerIdx {
					t.Fatalf("会员赠送账本必须在算力账户锁之后写入，实际=%v", tableOrder)
				}

				stored := loadLockOrderMembershipOrder(t, store, order.ID)
				wantEnd := base.Add(30 * 24 * time.Hour)
				if stored.Status != paymentdto.PaymentOrderStatusCredited || stored.ProviderTradeNo != "trade-membership-lock" ||
					stored.MembershipStartsAt != baseStr || stored.MembershipEndsAt != wantEnd.Format(time.RFC3339) || stored.MembershipGroup != "vip" {
					t.Fatalf("会员订单履约结果异常: %+v", stored)
				}
				user, found, err := userssvc.FindAuthAccountByID(store, userID)
				if err != nil || !found || user.MembershipUntil != wantEnd.Format(time.RFC3339) || user.UserGroup != usersdto.DefaultUserGroupCode {
					t.Fatalf("用户会员到期/基础分组异常: %+v found=%v err=%v", user, found, err)
				}
				if got := countLockOrderMembershipBonusLedger(t, store, userID); got != 1 {
					t.Fatalf("会员赠送账本应为 1 条: %d", got)
				}
				assertLockOrderAccountState(t, store, userID, 1_000_000, 0)

				// 重复通知幂等：同流水号不重复发放，不同流水号按凭据冲突拒绝。
				if err := paymentgateway.FulfillPaymentOrder(store, order.MerchantOrderNo, "trade-membership-lock", "notify:replay", baseStr); err != nil {
					t.Fatalf("重复通知应幂等: %v", err)
				}
				if err := paymentgateway.FulfillPaymentOrder(store, order.MerchantOrderNo, "trade-membership-other", "notify:conflict", baseStr); err == nil {
					t.Fatal("同订单不同渠道流水必须拒绝")
				}
				if got := countLockOrderMembershipBonusLedger(t, store, userID); got != 1 {
					t.Fatalf("重复通知后赠送账本不应增加: %d", got)
				}
				assertLockOrderAccountState(t, store, userID, 1_000_000, 0)
			})

			t.Run("membership-fulfill-concurrent-orders-serialize-renewal-chain", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
				baseStr := base.Format(time.RFC3339)
				const userID = "u-membership-concurrent"
				createLockOrderMembershipUser(t, store, userID, "membership-concurrent")
				createLockOrderMembershipProduct(t, store, "membership-concurrent-30d")
				orders := make([]paymentmodel.PaymentOrder, 0, 4)
				for i := range 4 {
					orders = append(orders, createLockOrderMembershipOrder(t, store, userID,
						"po-membership-concurrent-"+string(rune('a'+i)), "mch-membership-concurrent-"+string(rune('a'+i)),
						"membership-concurrent-30d", baseStr))
				}
				var wg sync.WaitGroup
				start := make(chan struct{})
				errs := make(chan error, len(orders))
				for i := range orders {
					i := i
					wg.Add(1)
					go func() {
						defer wg.Done()
						<-start
						errs <- paymentgateway.FulfillPaymentOrder(store, orders[i].MerchantOrderNo, "trade-membership-"+orders[i].ID, "notify:concurrent", baseStr)
					}()
				}
				close(start)
				wg.Wait()
				close(errs)
				for err := range errs {
					if err != nil {
						t.Fatalf("并发会员履约失败: %v", err)
					}
				}
				var stored []paymentmodel.PaymentOrder
				if err := store.Where("user_id = ?", userID).Order("membership_starts_at asc").Find(&stored).Error; err != nil {
					t.Fatal(err)
				}
				if len(stored) != 4 {
					t.Fatalf("会员订单数 = %d, want 4", len(stored))
				}
				cursor := base
				for i, item := range stored {
					if item.Status != paymentdto.PaymentOrderStatusCredited || item.MembershipGroup != "vip" {
						t.Fatalf("并发订单 %d 未正确入账: %+v", i, item)
					}
					startAt, parseErr := time.Parse(time.RFC3339, item.MembershipStartsAt)
					if parseErr != nil || !startAt.Equal(cursor) {
						t.Fatalf("续期窗口 %d 起点重叠或丢失: start=%s want=%s err=%v", i, item.MembershipStartsAt, cursor.Format(time.RFC3339), parseErr)
					}
					wantEnd := cursor.Add(30 * 24 * time.Hour)
					endAt, endErr := time.Parse(time.RFC3339, item.MembershipEndsAt)
					if endErr != nil || !endAt.Equal(wantEnd) {
						t.Fatalf("续期窗口 %d 终点异常: end=%s want=%s err=%v", i, item.MembershipEndsAt, wantEnd.Format(time.RFC3339), endErr)
					}
					cursor = wantEnd
				}
				user, found, err := userssvc.FindAuthAccountByID(store, userID)
				if err != nil || !found || user.MembershipUntil != cursor.Format(time.RFC3339) {
					t.Fatalf("并发会员履约后用户到期时间异常: %+v found=%v err=%v", user, found, err)
				}
				if got := countLockOrderMembershipBonusLedger(t, store, userID); got != 4 {
					t.Fatalf("并发会员履约赠送账本 = %d, want 4", got)
				}
				assertLockOrderAccountState(t, store, userID, 4_000_000, 0)
			})

			t.Run("membership-first-blocks-paid-task-creation-until-commit", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
				baseStr := base.Format(time.RFC3339)
				createLockOrderMembershipProduct(t, store, "membership-task-a-30d")
				order := createLockOrderMembershipOrder(t, store, f.userID, "po-membership-task-a", "mch-membership-task-a", "membership-task-a-30d", baseStr)
				staged := stageApprovedMediaPaymentWith(t, f, "call-membership-a", "会员并发建单 A", 100)
				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_membership_blocks_task_a"
				registerLockOrderUpdateCallback(t, store, callbackName, func(tx *gorm.DB) {
					if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "payment_orders" {
						return
					}
					once.Do(func() {
						close(entered)
						<-release
					})
				})
				fulfillDone := make(chan error, 1)
				go func() {
					fulfillDone <- paymentgateway.FulfillPaymentOrder(store, order.MerchantOrderNo, "trade-membership-task-a", "notify:task-a", baseStr)
				}()
				waitTestSignal(t, entered, "会员履约未进入 payment_orders 更新")
				var committed atomic.Int32
				taskDone := make(chan error, 1)
				go func() {
					_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { committed.Add(1) })
					taskDone <- err
				}()
				select {
				case err := <-taskDone:
					t.Fatalf("会员履约提交前建单不得提前完成: %v", err)
				case <-time.After(180 * time.Millisecond):
				}
				tasksMid, ordersMid, ledgerMid := countBillingRows(t, store, f.userID)
				if tasksMid != 0 || ordersMid != 0 || ledgerMid != 0 || committed.Load() != 0 {
					t.Fatalf("会员履约提交前建单不得产生副作用: tasks=%d orders=%d ledger=%d committed=%d", tasksMid, ordersMid, ledgerMid, committed.Load())
				}
				armed.Store(false)
				close(release)
				if err := awaitTestError(t, fulfillDone, "会员履约未完成"); err != nil {
					t.Fatalf("fulfill membership: %v", err)
				}
				if err := awaitTestError(t, taskDone, "建单未完成（可能死锁）"); err != nil {
					t.Fatalf("paid task after membership: %v", err)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || committed.Load() != 1 {
					t.Fatalf("会员/建单结果异常: tasks=%d orders=%d ledger=%d committed=%d", tasks, orders, ledger, committed.Load())
				}
				if got := countLockOrderMembershipBonusLedger(t, store, f.userID); got != 1 {
					t.Fatalf("会员履约赠送账本 = %d, want 1", got)
				}
				assertLockOrderAccountState(t, store, f.userID, 100_000_000, 1_000_000)
			})

			t.Run("paid-task-creation-first-blocks-membership-until-commit", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				f := newBillingChainFixtureOnStore(t, store, 1_000_000)
				base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
				baseStr := base.Format(time.RFC3339)
				createLockOrderMembershipProduct(t, store, "membership-task-b-30d")
				order := createLockOrderMembershipOrder(t, store, f.userID, "po-membership-task-b", "mch-membership-task-b", "membership-task-b-30d", baseStr)
				staged := stageApprovedMediaPaymentWith(t, f, "call-membership-b", "会员并发建单 B", 100)
				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_task_blocks_membership_b"
				registerLockOrderCallback(t, store, callbackName, func(tx *gorm.DB) {
					if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "tasks" {
						return
					}
					once.Do(func() {
						close(entered)
						<-release
					})
				})
				var committed atomic.Int32
				taskDone := make(chan error, 1)
				go func() {
					_, err := f.createQuotedTask(staged, f.consumeCard(staged), func() { committed.Add(1) })
					taskDone <- err
				}()
				waitTestSignal(t, entered, "建单未进入 tasks 写入")
				fulfillDone := make(chan error, 1)
				go func() {
					fulfillDone <- paymentgateway.FulfillPaymentOrder(store, order.MerchantOrderNo, "trade-membership-task-b", "notify:task-b", baseStr)
				}()
				select {
				case err := <-fulfillDone:
					t.Fatalf("建单提交前会员履约不得提前完成: %v", err)
				case <-time.After(180 * time.Millisecond):
				}
				if got := countLockOrderMembershipBonusLedger(t, store, f.userID); got != 0 {
					t.Fatalf("建单提交前会员履约不得发放赠送账本: %d", got)
				}
				armed.Store(false)
				close(release)
				if err := awaitTestError(t, taskDone, "建单未完成"); err != nil {
					t.Fatalf("paid task: %v", err)
				}
				if err := awaitTestError(t, fulfillDone, "会员履约未完成（可能死锁）"); err != nil {
					t.Fatalf("fulfill membership: %v", err)
				}
				tasks, orders, ledger := countBillingRows(t, store, f.userID)
				if tasks != 1 || orders != 1 || ledger != 1 || committed.Load() != 1 {
					t.Fatalf("建单/会员结果异常: tasks=%d orders=%d ledger=%d committed=%d", tasks, orders, ledger, committed.Load())
				}
				if got := countLockOrderMembershipBonusLedger(t, store, f.userID); got != 1 {
					t.Fatalf("会员履约赠送账本 = %d, want 1", got)
				}
				assertLockOrderAccountState(t, store, f.userID, 100_000_000, 1_000_000)
			})

			t.Run("deactivation-first-membership-still-grants", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
				baseStr := base.Format(time.RFC3339)
				const userID = "u-membership-deact-first"
				createLockOrderMembershipUser(t, store, userID, "membership-deact-first")
				createLockOrderMembershipProduct(t, store, "membership-deact-30d")
				order := createLockOrderMembershipOrder(t, store, userID, "po-membership-deact-1", "mch-membership-deact-1", "membership-deact-30d", baseStr)
				authSvc := newAuthApplication(store, usersapp.New(store, usersapp.Deps{}), lockOrderAuthHooks())
				admin, err := authSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
					Username: "lock-admin-membership-a", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
				}, "Secret12345!")
				if err != nil {
					t.Fatalf("create admin: %v", err)
				}
				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_deact_first_membership"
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
						ID: userID, Username: "membership-deact-first", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
					}, "")
					deactivateDone <- err
				}()
				waitTestSignal(t, entered, "停用事务未进入 users 更新")
				fulfillDone := make(chan error, 1)
				go func() {
					fulfillDone <- paymentgateway.FulfillPaymentOrder(store, order.MerchantOrderNo, "trade-membership-deact-1", "notify:deact-1", baseStr)
				}()
				select {
				case err := <-fulfillDone:
					t.Fatalf("停用事务提交前会员履约不得提前完成: %v", err)
				case <-time.After(180 * time.Millisecond):
				}
				armed.Store(false)
				close(release)
				if err := awaitTestError(t, deactivateDone, "停用事务未完成"); err != nil {
					t.Fatalf("deactivate: %v", err)
				}
				if err := awaitTestError(t, fulfillDone, "会员履约未完成（可能死锁）"); err != nil {
					t.Fatalf("fulfill after deactivation: %v", err)
				}
				// 真实支付已完成，不因账号随后停用丢失；停用状态与会员权益同时保留。
				banned, found, err := userssvc.FindAuthAccountByID(store, userID)
				if err != nil || !found || banned.Status != userssvc.AuthStatusBan || banned.MembershipUntil == "" {
					t.Fatalf("停用后会员履约结果异常: %+v found=%v err=%v", banned, found, err)
				}
				stored := loadLockOrderMembershipOrder(t, store, order.ID)
				if stored.Status != paymentdto.PaymentOrderStatusCredited || stored.MembershipEndsAt != base.Add(30*24*time.Hour).Format(time.RFC3339) {
					t.Fatalf("会员订单未入账: %+v", stored)
				}
				if got := countLockOrderMembershipBonusLedger(t, store, userID); got != 1 {
					t.Fatalf("会员赠送账本 = %d, want 1", got)
				}
				assertLockOrderAccountState(t, store, userID, 1_000_000, 0)
			})

			t.Run("membership-first-blocks-deactivation-until-commit", func(t *testing.T) {
				store := openLockOrderStore(t, driver)
				base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
				baseStr := base.Format(time.RFC3339)
				const userID = "u-membership-first-deact"
				createLockOrderMembershipUser(t, store, userID, "membership-first-deact")
				createLockOrderMembershipProduct(t, store, "membership-deact2-30d")
				order := createLockOrderMembershipOrder(t, store, userID, "po-membership-deact-2", "mch-membership-deact-2", "membership-deact2-30d", baseStr)
				authSvc := newAuthApplication(store, usersapp.New(store, usersapp.Deps{}), lockOrderAuthHooks())
				admin, err := authSvc.SaveUser(context.Background(), nil, "", userssvc.AuthAccount{
					Username: "lock-admin-membership-b", Role: userssvc.AuthRoleAdmin, Status: userssvc.AuthStatusActive, UserGroup: "default",
				}, "Secret12345!")
				if err != nil {
					t.Fatalf("create admin: %v", err)
				}
				var armed atomic.Bool
				armed.Store(true)
				entered := make(chan struct{})
				release := make(chan struct{})
				var once sync.Once
				const callbackName = "test_lock_order_membership_first_deact"
				registerLockOrderUpdateCallback(t, store, callbackName, func(tx *gorm.DB) {
					if !armed.Load() || tx.Statement == nil || tx.Statement.Table != "payment_orders" {
						return
					}
					once.Do(func() {
						close(entered)
						<-release
					})
				})
				fulfillDone := make(chan error, 1)
				go func() {
					fulfillDone <- paymentgateway.FulfillPaymentOrder(store, order.MerchantOrderNo, "trade-membership-deact-2", "notify:deact-2", baseStr)
				}()
				waitTestSignal(t, entered, "会员履约未进入 payment_orders 更新")
				deactivateDone := make(chan error, 1)
				go func() {
					_, err := authSvc.SaveUser(context.Background(), nil, admin.ID, userssvc.AuthAccount{
						ID: userID, Username: "membership-first-deact", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
					}, "")
					deactivateDone <- err
				}()
				select {
				case err := <-deactivateDone:
					t.Fatalf("会员履约提交前停用不得提前完成: %v", err)
				case <-time.After(180 * time.Millisecond):
				}
				active, found, err := userssvc.FindAuthAccountByID(store, userID)
				if err != nil || !found || active.Status != userssvc.AuthStatusActive {
					t.Fatalf("会员履约提交前账号不应已停用: %+v found=%v err=%v", active, found, err)
				}
				armed.Store(false)
				close(release)
				if err := awaitTestError(t, fulfillDone, "会员履约未完成"); err != nil {
					t.Fatalf("fulfill membership: %v", err)
				}
				if err := awaitTestError(t, deactivateDone, "停用未完成（可能死锁）"); err != nil {
					t.Fatalf("deactivate after membership: %v", err)
				}
				banned, found, err := userssvc.FindAuthAccountByID(store, userID)
				if err != nil || !found || banned.Status != userssvc.AuthStatusBan || banned.MembershipUntil == "" {
					t.Fatalf("会员履约提交后停用未生效或会员丢失: %+v found=%v err=%v", banned, found, err)
				}
				stored := loadLockOrderMembershipOrder(t, store, order.ID)
				if stored.Status != paymentdto.PaymentOrderStatusCredited {
					t.Fatalf("会员订单未入账: %+v", stored)
				}
				if got := countLockOrderMembershipBonusLedger(t, store, userID); got != 1 {
					t.Fatalf("会员赠送账本 = %d, want 1", got)
				}
				assertLockOrderAccountState(t, store, userID, 1_000_000, 0)
			})
		})
	}
}
