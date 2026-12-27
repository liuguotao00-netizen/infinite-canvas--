package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestWalletHistoryHydratesSettledNotesWithoutCorrelatedSubqueryAndFiltersByDateRange(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	if err := db.Exec(`INSERT INTO users (id, username, role, status) VALUES ('u-wh', 'alice-wallet', 'user', 'active')`).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	accountID := billingdto.PersonalAccountID("u-wh")

	orders := []billingmodel.BillingOrder{
		{
			ID: "bo-settled", UserID: "u-wh", BillingAccountID: accountID, IdempotencyKey: "k-settled",
			ModelKey: "gpt-image", Scene: "image", Status: billingdto.BillingStatusSettled,
			ReservedAmountMicrocredits: 1000, ActualAmountMicrocredits: 800, Note: "原始订单备注",
			CreatedAt: "2026-04-10T10:00:00Z", UpdatedAt: "2026-04-10T10:01:00Z",
		},
		{
			ID: "bo-settled-no-consume", UserID: "u-wh", BillingAccountID: accountID, IdempotencyKey: "k-settled-empty",
			ModelKey: "gpt-image", Scene: "image", Status: billingdto.BillingStatusSettled,
			ReservedAmountMicrocredits: 500, ActualAmountMicrocredits: 500, Note: "不应回退订单备注",
			CreatedAt: "2026-04-10T11:00:00Z", UpdatedAt: "2026-04-10T11:01:00Z",
		},
		{
			ID: "bo-refunded", UserID: "u-wh", BillingAccountID: accountID, IdempotencyKey: "k-refunded",
			ModelKey: "veo", Scene: "video", Status: billingdto.BillingStatusRefunded,
			ReservedAmountMicrocredits: 2000, RefundedAmountMicrocredits: 2000, ErrorText: "上游拒绝", Note: "fallback",
			CreatedAt: "2026-04-11T00:00:00Z", UpdatedAt: "2026-04-11T00:01:00Z",
		},
	}
	for i := range orders {
		if err := db.Create(&orders[i]).Error; err != nil {
			t.Fatalf("seed order %s: %v", orders[i].ID, err)
		}
	}
	ledgers := []billingmodel.CreditLedgerEntry{
		// bo-settled 有两条 consume 流水：必须取按 (created_at DESC, id DESC) 最新的一条。
		{
			ID: "led-c1", AccountID: accountID, UserID: "u-wh", Type: billingdto.CreditLedgerConsume,
			BillingOrderID: "bo-settled", AmountMicrocredits: -300, Note: "旧消费备注", CreatedAt: "2026-04-10T10:00:30Z",
		},
		{
			ID: "led-c2", AccountID: accountID, UserID: "u-wh", Type: billingdto.CreditLedgerConsume,
			BillingOrderID: "bo-settled", AmountMicrocredits: -500, Note: "最新结算备注", CreatedAt: "2026-04-10T10:01:00Z",
		},
		// reserve 流水必须隐藏。
		{
			ID: "led-res", AccountID: accountID, UserID: "u-wh", Type: billingdto.CreditLedgerReserve,
			AmountMicrocredits: -1000, Note: "预占隐藏", CreatedAt: "2026-04-10T09:59:00Z",
		},
		// 独立非订单充值流水必须展示。
		{
			ID: "led-topup", AccountID: accountID, UserID: "u-wh", Type: billingdto.CreditLedgerAdminGrant,
			AmountMicrocredits: 5000, Note: "管理员发放", CreatedAt: "2026-04-10T08:00:00Z",
		},
	}
	for i := range ledgers {
		if err := db.Create(&ledgers[i]).Error; err != nil {
			t.Fatalf("seed ledger %s: %v", ledgers[i].ID, err)
		}
	}

	// 1. 全量 WalletHistory
	entries, total, err := store.WalletHistory(accountID, kernel.Query{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("WalletHistory failed: %v", err)
	}
	if total != 4 || len(entries) != 4 {
		t.Fatalf("WalletHistory total=%d len=%d, want 4", total, len(entries))
	}
	byID := map[string]billingdto.CreditLedgerEntry{}
	for _, e := range entries {
		byID[e.ID] = e
	}
	if got := byID["bo-settled"].Note; got != "最新结算备注" {
		t.Fatalf("bo-settled note = %q, want 最新结算备注", got)
	}
	if got := byID["bo-settled-no-consume"].Note; got != "" {
		t.Fatalf("bo-settled-no-consume note = %q, want empty", got)
	}
	if got := byID["bo-refunded"].Note; got != "上游拒绝" {
		t.Fatalf("bo-refunded note = %q, want 上游拒绝", got)
	}
	if got := byID["led-topup"].Note; got != "管理员发放" {
		t.Fatalf("led-topup note = %q, want 管理员发放", got)
	}

	// 2. Date 范围过滤（2026-04-10 命中 3 条，排除 2026-04-11 的 bo-refunded）
	dayEntries, dayTotal, err := store.WalletHistory(accountID, kernel.Query{Date: "2026-04-10", Page: 1, PageSize: 20})
	if err != nil || dayTotal != 3 || len(dayEntries) != 3 {
		t.Fatalf("WalletHistory(2026-04-10) = (%d, %d, %v), want 3", len(dayEntries), dayTotal, err)
	}
	// 非法日期返回空集
	badEntries, badTotal, err := store.WalletHistory(accountID, kernel.Query{Date: "2026/04/10", Page: 1, PageSize: 20})
	if err != nil || badTotal != 0 || len(badEntries) != 0 {
		t.Fatalf("WalletHistory(invalid date) = (%d, %d, %v), want 0", len(badEntries), badTotal, err)
	}

	// 3. AdminWalletHistory 同样正确回填 settled note 并关联用户名
	dir := db.Table("users").Select("id, username")
	adminEntries, adminTotal, err := store.AdminWalletHistory(dir, kernel.Query{Date: "2026-04-10", Page: 1, PageSize: 20})
	if err != nil || adminTotal != 3 || len(adminEntries) != 3 {
		t.Fatalf("AdminWalletHistory(2026-04-10) = (%d, %d, %v), want 3", len(adminEntries), adminTotal, err)
	}
	for _, e := range adminEntries {
		if e.UserDisplayName != "alice-wallet" {
			t.Fatalf("admin entry %s missing display name: %+v", e.ID, e)
		}
		if e.ID == "bo-settled" && e.Note != "最新结算备注" {
			t.Fatalf("admin bo-settled note = %q, want 最新结算备注", e.Note)
		}
	}
}

func TestListBillingOrdersReviewUsesJoinInsteadOfInSubquery(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	staleTime := now.Add(-60 * time.Minute).Format(time.RFC3339)
	freshTime := now.Add(-5 * time.Minute).Format(time.RFC3339)

	if err := db.Exec(`INSERT INTO users (id, username, role, status) VALUES ('u-rev', 'bob-review', 'user', 'active')`).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	for _, task := range []struct {
		id     string
		status string
	}{
		{"t-failed", "failed"},
		{"t-running", "running"},
	} {
		if err := db.Exec(
			`INSERT INTO tasks (id, user_id, idempotency_key, request_hash, execution_kind, status, created_at, updated_at, storage_bytes) VALUES (?, 'u-rev', ?, ?, 'standard', ?, ?, ?, 0)`,
			task.id, "idem-"+task.id, "hash-"+task.id, task.status, now, now,
		).Error; err != nil {
			t.Fatalf("seed task %s: %v", task.id, err)
		}
	}

	seedOrders := []billingmodel.BillingOrder{
		// 应命中：uncertain
		{ID: "bo-uncertain", UserID: "u-rev", IdempotencyKey: "k1", Status: billingdto.BillingStatusUncertain, CreatedAt: freshTime, UpdatedAt: freshTime},
		// 应命中：running 且超过 40 分钟
		{ID: "bo-running-stale", UserID: "u-rev", IdempotencyKey: "k2", Status: billingdto.BillingStatusRunning, CreatedAt: staleTime, UpdatedAt: staleTime},
		// 应命中：reserved 且关联已失败任务
		{ID: "bo-reserved-failed-task", UserID: "u-rev", IdempotencyKey: "k3", Status: billingdto.BillingStatusReserved, TaskID: "t-failed", CreatedAt: freshTime, UpdatedAt: freshTime},
		// 不应命中：running 但未超时
		{ID: "bo-running-fresh", UserID: "u-rev", IdempotencyKey: "k4", Status: billingdto.BillingStatusRunning, CreatedAt: freshTime, UpdatedAt: freshTime},
		// 不应命中：reserved 且任务仍在运行
		{ID: "bo-reserved-live-task", UserID: "u-rev", IdempotencyKey: "k5", Status: billingdto.BillingStatusReserved, TaskID: "t-running", CreatedAt: freshTime, UpdatedAt: freshTime},
		// 不应命中：已结算
		{ID: "bo-settled", UserID: "u-rev", IdempotencyKey: "k6", Status: billingdto.BillingStatusSettled, CreatedAt: freshTime, UpdatedAt: freshTime},
	}
	for i := range seedOrders {
		if err := db.Create(&seedOrders[i]).Error; err != nil {
			t.Fatalf("seed order %s: %v", seedOrders[i].ID, err)
		}
	}

	failedIDs := db.Table("tasks").Select("id").Where("status IN ?", []string{"failed", "cancelled"})
	dir := db.Table("users").Select("id, username")

	items, usernames, total, err := store.ListBillingOrders(failedIDs, dir, "review", "", 1, 20)
	if err != nil {
		t.Fatalf("ListBillingOrders(review) failed: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("review orders total=%d len=%d items=%+v, want 3", total, len(items), items)
	}
	if usernames["u-rev"] != "bob-review" {
		t.Fatalf("usernames = %+v, want bob-review", usernames)
	}
	gotIDs := map[string]bool{}
	for _, it := range items {
		gotIDs[it.ID] = true
	}
	for _, want := range []string{"bo-uncertain", "bo-running-stale", "bo-reserved-failed-task"} {
		if !gotIDs[want] {
			t.Fatalf("expected review order %s missing from %+v", want, gotIDs)
		}
	}

	// 带用户名关键字检索同样命中并保持 count == len
	kwItems, _, kwTotal, err := store.ListBillingOrders(
		db.Table("tasks").Select("id").Where("status IN ?", []string{"failed", "cancelled"}),
		db.Table("users").Select("id, username"),
		"review", "bob-review", 1, 20,
	)
	if err != nil || kwTotal != 3 || len(kwItems) != 3 {
		t.Fatalf("ListBillingOrders(review, keyword) = (%d, %d, %v), want 3", len(kwItems), kwTotal, err)
	}
}
