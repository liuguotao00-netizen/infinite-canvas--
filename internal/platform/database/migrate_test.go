package database_test

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"regexp"
	"strings"
	"sync"
	"testing"

	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/database/migrations"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

var baselineCreateTablePattern = regexp.MustCompile(`(?im)^\s*CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:"?([a-z0-9_]+)"?)`)

// countBaselineBusinessTables 从 00001_init.sql 单源解析除 schema_meta 外的业务表总数，消除手工魔数漂移。
func countBaselineBusinessTables(t *testing.T) int64 {
	t.Helper()
	upSQL, err := migrations.BaselineUpSQL("postgres")
	if err != nil {
		t.Fatalf("BaselineUpSQL(postgres): %v", err)
	}
	seen := make(map[string]struct{})
	for _, match := range baselineCreateTablePattern.FindAllStringSubmatch(upSQL, -1) {
		name := strings.ToLower(strings.TrimSpace(match[1]))
		if name == "" || name == "schema_meta" {
			continue
		}
		seen[name] = struct{}{}
	}
	return int64(len(seen))
}

func openEmptyIsolatedPostgres(t *testing.T) (*gorm.DB, string, string) {
	t.Helper()
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, schemaName := testdb.CreateIsolatedTestSchema(t, baseDSN)
	db, err := database.Open("postgres", tenantDSN)
	if err != nil {
		t.Fatalf("open isolated postgres: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return db, tenantDSN, schemaName
}

func TestOpenRejectsSQLiteAndUnsupportedDriver(t *testing.T) {
	for _, driver := range []string{"sqlite", "mysql", "unknown"} {
		if database.IsSupportedDriver(driver) {
			t.Fatalf("driver %q must not be supported", driver)
		}
		if _, err := database.Open(driver, "postgres://unused"); err == nil {
			t.Fatalf("Open(%q) should fail", driver)
		}
	}
	if !database.IsSupportedDriver("postgres") {
		t.Fatal("postgres driver must be supported")
	}
}

func TestBaselineSQLFingerprintDeterministic(t *testing.T) {
	fp1, err := migrations.BaselineSQLFingerprint("postgres")
	if err != nil {
		t.Fatal(err)
	}
	fp2, err := migrations.BaselineSQLFingerprint("postgres")
	if err != nil {
		t.Fatal(err)
	}
	if len(fp1) != 64 || fp1 != fp2 {
		t.Fatalf("unexpected fingerprint: %q vs %q", fp1, fp2)
	}
	if _, err := migrations.BaselineSQLFingerprint("sqlite"); err == nil {
		t.Fatal("sqlite dialect must be rejected")
	}
	latest, err := database.LatestVersion()
	if err != nil || latest != 1 {
		t.Fatalf("LatestVersion=%d err=%v", latest, err)
	}
}

func TestUpDownStatusPostgres(t *testing.T) {
	ctx := context.Background()
	db, _, schemaName := openEmptyIsolatedPostgres(t)

	if err := database.EnsureUpToDate(ctx, db); !errors.Is(err, database.ErrMigrationPending) {
		t.Fatalf("empty db should be pending, got %v", err)
	}
	if current, err := database.CurrentVersion(ctx, db); err != nil || current != 0 {
		t.Fatalf("current=%d err=%v", current, err)
	}
	var gooseExists int64
	if err := db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_name = ?`, schemaName, goose.DefaultTablename).Scan(&gooseExists).Error; err != nil {
		t.Fatal(err)
	}
	if gooseExists != 0 {
		t.Fatal("CurrentVersion must not create goose_db_version on read-only check")
	}

	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("Up failed: %v", err)
	}
	if err := database.EnsureUpToDate(ctx, db); err != nil {
		t.Fatalf("EnsureUpToDate failed: %v", err)
	}
	// 验证 00001_init.sql 声明的全部业务表（>= 113 张）+ schema_meta 全部落库且记录了正确的 SHA-256 指纹。
	expectedBizTables := countBaselineBusinessTables(t)
	if expectedBizTables < 113 {
		t.Fatalf("baseline business table count = %d, want >= 113", expectedBizTables)
	}
	var tableCount int64
	if err := db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE' AND table_name NOT IN (?, 'schema_meta')`, schemaName, goose.DefaultTablename).Scan(&tableCount).Error; err != nil {
		t.Fatal(err)
	}
	if tableCount != expectedBizTables {
		t.Fatalf("business table count = %d, want %d", tableCount, expectedBizTables)
	}
	wantFP, err := migrations.BaselineSQLFingerprint("postgres")
	if err != nil {
		t.Fatal(err)
	}
	var gotFP string
	if err := db.Raw(`SELECT value FROM schema_meta WHERE key = 'baseline_sha256'`).Scan(&gotFP).Error; err != nil {
		t.Fatal(err)
	}
	if gotFP != wantFP {
		t.Fatalf("stored fingerprint = %q, want %q", gotFP, wantFP)
	}

	// 验证关键部分唯一索引谓词、会话永久防复用唯一墓碑索引与复合主键。
	for name, wantSub := range map[string]string{
		"idx_channel_model_key_active":              "deleted_at IS NULL",
		"idx_payment_reconciliation_running_unique": "running",
		"ux_payment_provider_trade_no":              "provider_trade_no",
	} {
		var indexDef string
		if err := db.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = ? AND indexname = ?`, schemaName, name).Scan(&indexDef).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(indexDef, "UNIQUE INDEX") || !strings.Contains(indexDef, "WHERE") || !strings.Contains(indexDef, wantSub) {
			t.Fatalf("partial unique index %s invalid: %s", name, indexDef)
		}
	}
	var deletionScopeIdx string
	if err := db.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = ? AND indexname = 'ux_agent_conversation_deletions_scope'`, schemaName).Scan(&deletionScopeIdx).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(deletionScopeIdx, "UNIQUE INDEX") || !strings.Contains(deletionScopeIdx, "conversation_id") {
		t.Fatalf("unique tombstone index ux_agent_conversation_deletions_scope invalid: %s", deletionScopeIdx)
	}
	var leasePK []string
	if err := db.Raw(`
		SELECT a.attname
		FROM pg_index i
		JOIN pg_class c ON c.oid = i.indrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.attnum
		WHERE i.indisprimary AND n.nspname = ? AND c.relname = 'canvas_edit_leases'
		ORDER BY k.ord`, schemaName).Scan(&leasePK).Error; err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(leasePK, ","); got != "owner_key,canvas_id,node_id" {
		t.Fatalf("canvas_edit_leases PK = %q", got)
	}

	status, err := database.Status(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(status) != 1 || status[0].Version != 1 || status[0].State != string(goose.StateApplied) {
		t.Fatalf("unexpected status: %+v", status)
	}

	if err := database.Down(ctx, db); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	var remaining int64
	if err := db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_type = 'BASE TABLE' AND table_name <> ?`, schemaName, goose.DefaultTablename).Scan(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("rollback left %d tables", remaining)
	}

	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("second Up failed: %v", err)
	}
	if err := database.EnsureUpToDate(ctx, db); err != nil {
		t.Fatalf("EnsureUpToDate after re-up failed: %v", err)
	}
}

func TestEnsureUpToDateRejectsStaleFingerprintReadOnly(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		tamper string
	}{
		{name: "fingerprint_mismatch", tamper: `UPDATE schema_meta SET value = '0000000000000000000000000000000000000000000000000000000000000000' WHERE key = 'baseline_sha256'`},
		{name: "missing_schema_meta", tamper: `DROP TABLE schema_meta`},
		{name: "unversioned_non_empty_schema", tamper: `DROP TABLE goose_db_version`},
		{name: "version_mismatch", tamper: `UPDATE goose_db_version SET version_id = 3 WHERE version_id = 1`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testdb.OpenTestDB(t)
			if err := db.Exec(`INSERT INTO settings (key, value, created_at, updated_at) VALUES ('preserve-me', '{}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(tc.tamper).Error; err != nil {
				t.Fatalf("tamper %s: %v", tc.name, err)
			}
			for _, fn := range []func(context.Context, *gorm.DB) error{database.EnsureUpToDate, database.Up, database.Down} {
				if err := fn(ctx, db); !errors.Is(err, database.ErrMigrationPending) {
					t.Fatalf("stale db accepted (%s): %v", tc.name, err)
				}
			}
			var preserved int64
			if err := db.Raw(`SELECT COUNT(*) FROM settings WHERE key = 'preserve-me'`).Scan(&preserved).Error; err != nil {
				t.Fatal(err)
			}
			if preserved != 1 {
				t.Fatalf("stale db rows modified: preserved=%d", preserved)
			}
		})
	}
}

func TestConcurrentPostgresMigrationOnlyRunsOnce(t *testing.T) {
	ctx := context.Background()
	db1, tenantDSN, _ := openEmptyIsolatedPostgres(t)
	db2, err := database.Open("postgres", tenantDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close(db2)

	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, db := range []*gorm.DB{db1, db2} {
		i, db := i, db
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = database.Up(ctx, db)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent up[%d] failed: %v", i, err)
		}
	}
	if err := database.EnsureUpToDate(ctx, db1); err != nil {
		t.Fatalf("EnsureUpToDate failed: %v", err)
	}
}

func TestOpenTestDBMigratesAndCleansUp(t *testing.T) {
	db := testdb.OpenTestDB(t)
	if err := database.EnsureUpToDate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable("users") {
		t.Fatal("OpenTestDB did not run migrations")
	}
}

func TestMigrationDisablesAndRestoresStatementTimeout(t *testing.T) {
	ctx := context.Background()
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, _ := testdb.CreateIsolatedTestSchema(t, baseDSN)

	// 故意将运行期 statement_timeout 设为 100ms 且 MaxOpenConns=1，
	// 验证迁移期间通过 SET statement_timeout = 0 完成全量基线表 DDL 且不会中断，
	// 迁移结束后同一连接归还池前被 RESET 恢复为 100ms。
	db, err := database.OpenWithPoolConfig("postgres", tenantDSN, database.PoolConfig{
		MaxOpenConns:       1,
		MaxIdleConns:       1,
		StatementTimeoutMS: 100,
	})
	if err != nil {
		t.Fatalf("open postgres with short statement_timeout: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })

	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("Up with short pool statement_timeout failed: %v", err)
	}
	if err := database.EnsureUpToDate(ctx, db); err != nil {
		t.Fatalf("EnsureUpToDate failed: %v", err)
	}

	var restoredTimeout string
	if err := db.Raw(`SHOW statement_timeout`).Scan(&restoredTimeout).Error; err != nil {
		t.Fatalf("SHOW statement_timeout: %v", err)
	}
	if restoredTimeout != "100ms" {
		t.Fatalf("statement_timeout after migration = %q, want 100ms", restoredTimeout)
	}
}
