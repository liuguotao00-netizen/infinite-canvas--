package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
	logsrepository "mfncanvas/internal/modules/logs/repository"
)

func TestAdminAPICallLogsKeywordUsesOwnerDirectories(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	if err := store.Exec(`INSERT INTO users (id, username, display_name, role, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"u-kw", "keyword-user", "展示昵称_100%", "user", "active", now.Format(time.RFC3339), now.Format(time.RFC3339)).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(`INSERT INTO model_channels (id, name, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		"ch-kw", "keyword-channel", true, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&logsmodel.ApiCallLog{
		ID: "log-kw-1", UserID: "u-kw", ChannelID: "ch-kw", Model: "m", Capability: "image",
		RequestKind: logsdto.ApiCallRequestKindCreate, Status: logsdto.ApiCallStatusSucceeded,
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{
		UserDirectory: func(db *gorm.DB) *gorm.DB {
			return db.Table("users").Select("id", "username", "display_name")
		},
		ChannelDirectory: func(db *gorm.DB) *gorm.DB {
			return db.Table("model_channels").Select("id", "name")
		},
		NormalizeAnalyticsFilter: func(q AnalyticsQuery) logsdto.AnalyticsFilter {
			return logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)}
		},
	})
	page, err := svc.AdminAPICallLogs(context.Background(), Actor{ID: "admin", Role: "admin"}, APICallLogQuery{Keyword: "keyword-user", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Logs) != 1 || page.Logs[0].ID != "log-kw-1" {
		t.Fatalf("username keyword page=%+v", page)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), Actor{ID: "admin", Role: "admin"}, APICallLogQuery{Keyword: "keyword-channel", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 {
		t.Fatalf("channel keyword total=%d", page.Total)
	}
	// 验证按 display_name 检索及 LIKE 通配符 _ / % 转义生效（"100%" 仅命中字面 100%，"100X" 不应命中）。
	page, err = svc.AdminAPICallLogs(context.Background(), Actor{ID: "admin", Role: "admin"}, APICallLogQuery{Keyword: "展示昵称_100%", Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 {
		t.Fatalf("display_name literal wildcard search failed: page=%+v err=%v", page, err)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), Actor{ID: "admin", Role: "admin"}, APICallLogQuery{Keyword: "%", Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 {
		t.Fatalf("literal percent search failed: page=%+v err=%v", page, err)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), Actor{ID: "admin", Role: "admin"}, APICallLogQuery{Keyword: "keyword_user", Page: 1, PageSize: 20})
	if err != nil || page.Total != 0 {
		t.Fatalf("unescaped underscore wildcard should not match hyphen: page=%+v err=%v", page, err)
	}
	if _, _, err := logsrepository.NewStore(store).QueryAPICallLogs(logsrepository.APICallLogFilter{
		AnalyticsFilter: logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)},
		Keyword:         "keyword-user",
	}); err == nil {
		t.Fatal("keyword search without directory projections must fail")
	}
}

func TestAdminAPICallLogsDecorateFailureIsExplicit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	if err := store.Create(&logsmodel.ApiCallLog{
		ID: "log-dec-1", UserID: "u-dec", ChannelID: "ch-dec", Model: "m",
		RequestKind: logsdto.ApiCallRequestKindCreate, Status: logsdto.ApiCallStatusSucceeded,
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{
		UsersByIDs: func(db *gorm.DB, ids []string) (map[string]UserInfo, error) {
			return nil, errString("users unavailable")
		},
		NormalizeAnalyticsFilter: func(q AnalyticsQuery) logsdto.AnalyticsFilter {
			return logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)}
		},
	})
	if _, err := svc.AdminAPICallLogs(context.Background(), Actor{ID: "admin", Role: "admin"}, APICallLogQuery{Page: 1, PageSize: 20}); err == nil {
		t.Fatal("user decorate failure must propagate")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestAdminAPICallLogsKeywordRequiresDirectories(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{
		NormalizeAnalyticsFilter: func(q AnalyticsQuery) logsdto.AnalyticsFilter {
			now := time.Now().UTC()
			return logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)}
		},
	})
	if _, err := svc.AdminAPICallLogs(context.Background(), Actor{ID: "admin", Role: "admin"}, APICallLogQuery{Keyword: "x"}); err == nil {
		t.Fatal("missing directory projections must fail keyword search")
	}
}
