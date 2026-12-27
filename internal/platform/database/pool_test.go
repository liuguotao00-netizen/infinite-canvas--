package database

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"
)

func TestInjectPostgresSessionTimeoutsDefaultsAndPreservation(t *testing.T) {
	defaults := PoolConfig{}

	// 1. URI 格式无 query 参数。
	uriNoQuery, err := injectPostgresSessionTimeouts("postgres://u:p@127.0.0.1:5432/mydb", defaults)
	if err != nil {
		t.Fatalf("inject uriNoQuery: %v", err)
	}
	parsed, err := pgx.ParseConfig(uriNoQuery)
	if err != nil {
		t.Fatalf("parse uriNoQuery %q: %v", uriNoQuery, err)
	}
	if parsed.RuntimeParams["statement_timeout"] != "15000" ||
		parsed.RuntimeParams["lock_timeout"] != "5000" ||
		parsed.RuntimeParams["idle_in_transaction_session_timeout"] != "30000" {
		t.Fatalf("unexpected uriNoQuery params: %+v", parsed.RuntimeParams)
	}

	// 2. URI 格式带已有参数与显式覆盖参数时不得覆盖调用方指定值。
	uriExplicit, err := injectPostgresSessionTimeouts(
		"postgres://u:p@127.0.0.1:5432/mydb?sslmode=disable&statement_timeout=9000",
		defaults,
	)
	if err != nil {
		t.Fatalf("inject uriExplicit: %v", err)
	}
	parsedExplicit, err := pgx.ParseConfig(uriExplicit)
	if err != nil {
		t.Fatalf("parse uriExplicit: %v", err)
	}
	if parsedExplicit.RuntimeParams["statement_timeout"] != "9000" {
		t.Fatalf("explicit statement_timeout overwritten: %+v", parsedExplicit.RuntimeParams)
	}
	if parsedExplicit.RuntimeParams["lock_timeout"] != "5000" ||
		parsedExplicit.RuntimeParams["idle_in_transaction_session_timeout"] != "30000" {
		t.Fatalf("missing default timeouts not injected: %+v", parsedExplicit.RuntimeParams)
	}

	// 3. KV 格式 DSN 与 options=-c 显式参数保留。
	kvExplicit, err := injectPostgresSessionTimeouts(
		"host=127.0.0.1 port=5432 user=postgres dbname=test sslmode=disable options='-c lock_timeout=2500'",
		PoolConfig{StatementTimeoutMS: 22000, LockTimeoutMS: 5000, IdleInTxTimeoutMS: 44000},
	)
	if err != nil {
		t.Fatalf("inject kvExplicit: %v", err)
	}
	parsedKV, err := pgx.ParseConfig(kvExplicit)
	if err != nil {
		t.Fatalf("parse kvExplicit: %v", err)
	}
	if parsedKV.RuntimeParams["statement_timeout"] != "22000" ||
		parsedKV.RuntimeParams["idle_in_transaction_session_timeout"] != "44000" {
		t.Fatalf("kv injected params = %+v", parsedKV.RuntimeParams)
	}
	if _, duplicated := parsedKV.RuntimeParams["lock_timeout"]; duplicated {
		t.Fatalf("lock_timeout in options must not be duplicated: %+v", parsedKV.RuntimeParams)
	}
}

func TestSanitizeSQLAndSlogGormLogger(t *testing.T) {
	raw := `INSERT INTO "users" (phone, password_hash, balance, bio, raw_hex) VALUES ('13800138000', 'it''s_top_secret', 99999.5, $$dollar_secret_body$$, 0xdeadbeef) WHERE id = $1 AND v2_col = E'escaped\'secret' LIMIT 20`
	got := sanitizeSQL(raw)
	for _, forbidden := range []string{"13800138000", "top_secret", "99999.5", "dollar_secret_body", "deadbeef", "escaped"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("sanitizeSQL leaked %q in %q", forbidden, got)
		}
	}
	for _, preserved := range []string{`"users"`, "$1", "v2_col", "VALUES (?, ?, ?, ?, ?)"} {
		if !strings.Contains(got, preserved) {
			t.Fatalf("sanitizeSQL lost template token %q in %q", preserved, got)
		}
	}

	var buf bytes.Buffer
	testLogger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	gormLog := newSlogGormLogger(200 * time.Millisecond)
	gormLog.logger = testLogger

	// 快速查询在默认 Warn 级别不应触发 fc() 或输出日志。
	fcCalled := false
	gormLog.Trace(context.Background(), time.Now(), func() (string, int64) {
		fcCalled = true
		return "SELECT 1", 1
	}, nil)
	if fcCalled || buf.Len() != 0 {
		t.Fatalf("fast query should not log at Warn level: fcCalled=%v buf=%s", fcCalled, buf.String())
	}

	// ErrRecordNotFound 不应作为错误日志输出。
	gormLog.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT * FROM users WHERE phone = '13900001111'", 0
	}, gorm.ErrRecordNotFound)
	if buf.Len() != 0 {
		t.Fatalf("ErrRecordNotFound should not emit error log: %s", buf.String())
	}

	// 慢查询 >= 200ms 输出 Warn，且只包含脱敏 SQL 模板。
	gormLog.Trace(context.Background(), time.Now().Add(-350*time.Millisecond), func() (string, int64) {
		return "SELECT * FROM users WHERE phone = '13900001111' AND id = 42", 1
	}, nil)
	out := buf.String()
	if !strings.Contains(out, `"level":"WARN"`) || !strings.Contains(out, "gorm slow query") {
		t.Fatalf("expected slow query WARN log, got: %s", out)
	}
	if strings.Contains(out, "13900001111") || strings.Contains(out, "id = 42") {
		t.Fatalf("slow query log leaked literal values: %s", out)
	}
	if !strings.Contains(out, "WHERE phone = ? AND id = ?") {
		t.Fatalf("slow query log missing sanitized SQL template: %s", out)
	}

	// 非 RecordNotFound 错误输出 Error 并脱敏。
	buf.Reset()
	gormLog.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "UPDATE users SET secret = 'my_secret_value' WHERE id = 7", 0
	}, errors.New("connection reset"))
	errOut := buf.String()
	if !strings.Contains(errOut, `"level":"ERROR"`) || !strings.Contains(errOut, "gorm query error") {
		t.Fatalf("expected query ERROR log, got: %s", errOut)
	}
	if strings.Contains(errOut, "my_secret_value") {
		t.Fatalf("error log leaked literal value: %s", errOut)
	}
}

func TestOpenAppliesPoolLimitsAndPostgresSessionTimeouts(t *testing.T) {
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, _ := testdb.CreateIsolatedTestSchema(t, baseDSN)

	// 默认 Open 应自动生效 50 连接上限与 15s / 5s / 30s 会话级超时。
	db, err := Open("postgres", tenantDSN)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() { _ = Close(db) })

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB failed: %v", err)
	}
	if got := sqlDB.Stats().MaxOpenConnections; got != 50 {
		t.Fatalf("default MaxOpenConnections = %d, want 50", got)
	}

	var stmtTimeout, lockTimeout, idleInTxTimeout string
	if err := db.Raw("SHOW statement_timeout").Scan(&stmtTimeout).Error; err != nil {
		t.Fatalf("SHOW statement_timeout: %v", err)
	}
	if err := db.Raw("SHOW lock_timeout").Scan(&lockTimeout).Error; err != nil {
		t.Fatalf("SHOW lock_timeout: %v", err)
	}
	if err := db.Raw("SHOW idle_in_transaction_session_timeout").Scan(&idleInTxTimeout).Error; err != nil {
		t.Fatalf("SHOW idle_in_transaction_session_timeout: %v", err)
	}
	if stmtTimeout != "15s" || lockTimeout != "5s" || idleInTxTimeout != "30s" {
		t.Fatalf("session timeouts = (%q, %q, %q), want (15s, 5s, 30s)", stmtTimeout, lockTimeout, idleInTxTimeout)
	}

	// OpenWithPoolConfig 与 ConfigurePool 显式覆盖验证。
	customDB, err := OpenWithPoolConfig("postgres", tenantDSN, PoolConfig{
		MaxOpenConns:       12,
		MaxIdleConns:       4,
		ConnMaxLifetime:    15 * time.Minute,
		ConnMaxIdleTime:    5 * time.Minute,
		StatementTimeoutMS: 9000,
		LockTimeoutMS:      3000,
		IdleInTxTimeoutMS:  12000,
	})
	if err != nil {
		t.Fatalf("OpenWithPoolConfig failed: %v", err)
	}
	t.Cleanup(func() { _ = Close(customDB) })
	customSQLDB, err := customDB.DB()
	if err != nil {
		t.Fatalf("customDB.DB failed: %v", err)
	}
	if got := customSQLDB.Stats().MaxOpenConnections; got != 12 {
		t.Fatalf("custom MaxOpenConnections = %d, want 12", got)
	}
	if err := customDB.Raw("SHOW statement_timeout").Scan(&stmtTimeout).Error; err != nil {
		t.Fatalf("SHOW custom statement_timeout: %v", err)
	}
	if stmtTimeout != "9s" {
		t.Fatalf("custom statement_timeout = %q, want 9s", stmtTimeout)
	}
	if err := ConfigurePool(customDB, PoolConfig{MaxOpenConns: 7, MaxIdleConns: 2}); err != nil {
		t.Fatalf("ConfigurePool failed: %v", err)
	}
	if got := customSQLDB.Stats().MaxOpenConnections; got != 7 {
		t.Fatalf("reconfigured MaxOpenConnections = %d, want 7", got)
	}
}
