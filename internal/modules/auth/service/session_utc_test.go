package service

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"testing"
	"time"

	authdto "mfncanvas/internal/modules/auth/dto"
	authmodel "mfncanvas/internal/modules/auth/model"
	authrepository "mfncanvas/internal/modules/auth/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// TestMain 在任何后台 goroutine（如 go-redis 连接池）启动前固定非 UTC 本地时区，
// 既保证 TestListSessionsComparesExpiresAtInUTC 真实运行在 UTC+8 下，又避免运行期改写全局 time.Local 触发 -race 报警。
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("CST", 8*3600)
	os.Exit(m.Run())
}

// TestListSessionsComparesExpiresAtInUTC 验证非 UTC 本地时区（如 UTC+8）下，
// ListSessions 使用 UTC RFC3339 比较 expires_at，不会把 8 小时内到期的活跃会话误判为已过期。
func TestListSessionsComparesExpiresAtInUTC(t *testing.T) {
	db := testdb.OpenTestDB(t)
	nowUTC := time.Now().UTC().Truncate(time.Second)
	repo := authrepository.NewStore(db)
	active := authmodel.UserSession{
		ID:               "sess-active-utc",
		UserID:           "u-tz",
		JTI:              "jti-1",
		RefreshTokenHash: "hash-active",
		CreatedAt:        nowUTC.Add(-time.Minute).Format(time.RFC3339),
		LastSeenAt:       nowUTC.Format(time.RFC3339),
		// 仅 30 分钟后过期：若按 +08:00 本地字符串比较会因 "T00:30Z" < "T08:00+08:00" 被误杀。
		ExpiresAt: nowUTC.Add(30 * time.Minute).Format(time.RFC3339),
	}
	expired := authmodel.UserSession{
		ID:               "sess-expired-utc",
		UserID:           "u-tz",
		JTI:              "jti-2",
		RefreshTokenHash: "hash-expired",
		CreatedAt:        nowUTC.Add(-2 * time.Hour).Format(time.RFC3339),
		LastSeenAt:       nowUTC.Add(-time.Hour).Format(time.RFC3339),
		ExpiresAt:        nowUTC.Add(-time.Minute).Format(time.RFC3339),
	}
	if err := repo.SaveSession(active); err != nil {
		t.Fatalf("save active session: %v", err)
	}
	if err := repo.SaveSession(expired); err != nil {
		t.Fatalf("save expired session: %v", err)
	}

	views, err := ListSessions(db, context.Background(), "u-tz", "sess-active-utc")
	if err != nil {
		t.Fatalf("ListSessions failed: %v", err)
	}
	if len(views) != 1 || views[0].ID != "sess-active-utc" || !views[0].Current {
		t.Fatalf("ListSessions under UTC+8 = %+v, want only sess-active-utc", views)
	}
}

func TestAuthRepositoryDateRangeFiltersMatchExactDay(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := authrepository.NewStore(db)

	if err := repo.SaveSmsSendRecord(authdto.SmsSendRecord{
		ID: "sms-1", RequestID: "req-1", PhoneMasked: "138****0001", Scene: "login",
		Provider: "aliyun", Status: authdto.SmsSendStatusSent, CreatedAt: "2026-04-10T00:00:00Z", UpdatedAt: "2026-04-10T00:00:00Z",
	}); err != nil {
		t.Fatalf("save sms-1: %v", err)
	}
	if err := repo.SaveSmsSendRecord(authdto.SmsSendRecord{
		ID: "sms-2", RequestID: "req-2", PhoneMasked: "138****0002", Scene: "login",
		Provider: "tencent", Status: authdto.SmsSendStatusFailed, CreatedAt: "2026-04-10T23:59:59Z", UpdatedAt: "2026-04-10T23:59:59Z",
	}); err != nil {
		t.Fatalf("save sms-2: %v", err)
	}
	if err := repo.SaveSmsSendRecord(authdto.SmsSendRecord{
		ID: "sms-3", RequestID: "req-3", PhoneMasked: "138****0003", Scene: "login",
		Provider: "aliyun", Status: authdto.SmsSendStatusSent, CreatedAt: "2026-04-11T00:00:00Z", UpdatedAt: "2026-04-11T00:00:00Z",
	}); err != nil {
		t.Fatalf("save sms-3: %v", err)
	}

	items, total, err := repo.ListSmsSendRecords(kernel.Query{Date: "2026-04-10", Page: 1, PageSize: 20})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("ListSmsSendRecords(2026-04-10) = (%d, %d, %v), want 2", len(items), total, err)
	}
	stats, err := repo.SmsSendStats("2026-04-10")
	if err != nil || stats.TodayTotal != 2 || stats.TodaySent != 1 || stats.TodayFailed != 1 || stats.TencentFailed != 1 {
		t.Fatalf("SmsSendStats(2026-04-10) = %+v err=%v", stats, err)
	}
	invalidItems, invalidTotal, err := repo.ListSmsSendRecords(kernel.Query{Date: "not-a-date", Page: 1, PageSize: 20})
	if err != nil || invalidTotal != 0 || len(invalidItems) != 0 {
		t.Fatalf("invalid date filter = (%d, %d, %v), want 0", len(invalidItems), invalidTotal, err)
	}
}
