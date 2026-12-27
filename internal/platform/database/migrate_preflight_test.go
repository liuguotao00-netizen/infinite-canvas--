package database

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	goosedb "github.com/pressly/goose/v3/database"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type sqlCountingLogger struct {
	gormlogger.Interface
	substr string
	count  *atomic.Int64
}

func (l sqlCountingLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	return sqlCountingLogger{Interface: l.Interface.LogMode(level), substr: l.substr, count: l.count}
}

func (l sqlCountingLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if fc != nil {
		sqlText, _ := fc()
		if strings.Contains(sqlText, l.substr) {
			l.count.Add(1)
		}
	}
	if l.Interface != nil {
		l.Interface.Trace(ctx, begin, fc, err)
	}
}

// TestPreflightFingerprintSupportsFutureUpgradesAndSingleCheck 验证：
//  1. 0 < current <= latest 且 baseline_sha256 匹配时放行（兼容未来正式发布后 v2+ 增量升级）；
//  2. current > latest 只读拒绝；
//  3. 0 < current < latest 但 baseline_sha256 不一致仍拒绝；
//  4. EnsureUpToDate 只执行一次 preflightFingerprint，不重复查询 schema_meta。
func TestPreflightFingerprintSupportsFutureUpgradesAndSingleCheck(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)
	dialect, err := dialectForDB(db)
	if err != nil {
		t.Fatalf("dialectForDB: %v", err)
	}

	// 1. 模拟未来代码 latest=2，数据库当前处于合法基线 v1（baseline_sha256 匹配）：预检应放行并返回 current=1。
	current, err := preflightFingerprintAgainst(ctx, db, dialect, 2)
	if err != nil || current != 1 {
		t.Fatalf("expected v1 -> v2 upgrade preflight pass, got current=%d err=%v", current, err)
	}

	// 2. 模拟数据库版本高于程序（current=1 > latest=0）：必须只读拒绝。
	if _, err := preflightFingerprintAgainst(ctx, db, dialect, 0); !errors.Is(err, ErrMigrationPending) {
		t.Fatalf("expected current > latest rejected, got %v", err)
	}

	// 3. EnsureUpToDate 单次预检：统计对 schema_meta 的查询次数必须严格等于 1（不再双重 preflightFingerprint）。
	var schemaMetaQueries atomic.Int64
	tracedDB := db.Session(&gorm.Session{
		Logger: sqlCountingLogger{
			Interface: db.Logger,
			substr:    "FROM schema_meta",
			count:     &schemaMetaQueries,
		},
	})
	if err := EnsureUpToDate(ctx, tracedDB); err != nil {
		t.Fatalf("EnsureUpToDate: %v", err)
	}
	if got := schemaMetaQueries.Load(); got != 1 {
		t.Fatalf("EnsureUpToDate queried schema_meta %d times, want 1 (no double preflight)", got)
	}

	// 4. 篡改 baseline_sha256 后，即使 current=1 < latest=2 也必须拒绝。
	if err := db.Exec(`UPDATE schema_meta SET value = 'deadbeef' WHERE key = 'baseline_sha256'`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := preflightFingerprintAgainst(ctx, db, dialect, 2); !errors.Is(err, ErrMigrationPending) {
		t.Fatalf("expected v1 -> v2 with mismatched baseline_sha256 rejected, got %v", err)
	}
}

type failingFingerprintStore struct {
	goosedb.Store
}

func (s failingFingerprintStore) Insert(ctx context.Context, db goosedb.DBTxConn, req goosedb.InsertRequest) error {
	if err := s.Store.Insert(ctx, db, req); err != nil {
		return err
	}
	if req.Version == 1 {
		return errors.New("simulated baseline_sha256 write failure")
	}
	return nil
}

// TestStatementTimeoutLockerSetsZeroAndResets 验证迁移会话锁激活期间 statement_timeout 确为 0，释放后恢复连接初始值。
func TestStatementTimeoutLockerSetsZeroAndResets(t *testing.T) {
	ctx := context.Background()
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, _ := testdb.CreateIsolatedTestSchema(t, baseDSN)

	db, err := OpenWithPoolConfig("postgres", tenantDSN, PoolConfig{
		MaxOpenConns:       1,
		MaxIdleConns:       1,
		StatementTimeoutMS: 250,
	})
	if err != nil {
		t.Fatalf("OpenWithPoolConfig: %v", err)
	}
	t.Cleanup(func() { _ = Close(db) })

	dialect, err := dialectForDB(db)
	if err != nil {
		t.Fatalf("dialectForDB: %v", err)
	}
	inner, err := dialect.GooseSessionLocker(ctx, db)
	if err != nil {
		t.Fatalf("GooseSessionLocker: %v", err)
	}
	locker := statementTimeoutSessionLocker{inner: inner}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB: %v", err)
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		t.Fatalf("sqlDB.Conn: %v", err)
	}
	defer conn.Close()

	if err := locker.SessionLock(ctx, conn); err != nil {
		t.Fatalf("SessionLock: %v", err)
	}
	var during string
	if err := conn.QueryRowContext(ctx, `SHOW statement_timeout`).Scan(&during); err != nil {
		t.Fatalf("SHOW statement_timeout during lock: %v", err)
	}
	if during != "0" {
		t.Fatalf("statement_timeout during migration lock = %q, want 0", during)
	}
	if err := locker.SessionUnlock(ctx, conn); err != nil {
		t.Fatalf("SessionUnlock: %v", err)
	}
	var after string
	if err := conn.QueryRowContext(ctx, `SHOW statement_timeout`).Scan(&after); err != nil {
		t.Fatalf("SHOW statement_timeout after unlock: %v", err)
	}
	if after != "250ms" {
		t.Fatalf("statement_timeout after unlock = %q, want 250ms", after)
	}
}

// TestBaselineFingerprintWriteSharesMigrationTransaction 验证基线指纹写入与 DDL/版本记录同事务：
// 指纹写入失败时整批建表与 goose_db_version=1 全部原子回滚，不残留半初始化库。
func TestBaselineFingerprintWriteSharesMigrationTransaction(t *testing.T) {
	ctx := context.Background()
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, _ := testdb.CreateIsolatedTestSchema(t, baseDSN)

	db, err := Open("postgres", tenantDSN)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = Close(db) })

	dialect, err := dialectForDB(db)
	if err != nil {
		t.Fatalf("dialectForDB: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB: %v", err)
	}
	migFS, err := dialect.MigrationFS()
	if err != nil {
		t.Fatalf("MigrationFS: %v", err)
	}
	rawStore, err := goosedb.NewStore(dialect.GooseDialect(), goose.DefaultTablename)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	provider, err := goose.NewProvider(
		goose.DialectCustom,
		sqlDB,
		migFS,
		goose.WithDisableGlobalRegistry(true),
		goose.WithStore(failingFingerprintStore{Store: rawStore}),
	)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	if _, err := provider.Up(ctx); err == nil {
		t.Fatal("expected provider.Up to fail when baseline_sha256 write fails")
	}

	tables, err := currentSchemaTables(db)
	if err != nil {
		t.Fatalf("currentSchemaTables: %v", err)
	}
	for _, table := range tables {
		if table != goose.DefaultTablename {
			t.Fatalf("migration rollback incomplete, found leftover table %q", table)
		}
	}
	current, err := CurrentVersion(ctx, db)
	if err != nil || current != 0 {
		t.Fatalf("expected current version 0 after rollback, got current=%d err=%v", current, err)
	}
}
