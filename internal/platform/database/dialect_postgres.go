package database

import (
	"context"
	"errors"
	"hash/fnv"
	"io/fs"
	"strings"
	"time"

	"mfncanvas/internal/platform/database/migrations"
	"mfncanvas/internal/platform/kernel"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type postgresDialect struct{}

func (postgresDialect) Name() string {
	return "postgres"
}

func (postgresDialect) GooseDialect() goose.Dialect {
	return goose.DialectPostgres
}

func (postgresDialect) OpenDialector(dsn string) gorm.Dialector {
	return postgres.Open(dsn)
}

func (postgresDialect) AdvisoryXactLock(tx *gorm.DB, namespace, key string) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", namespace+":"+key).Error
}

func (postgresDialect) AdvisoryXactLockKey(tx *gorm.DB, key int64) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(?)", key).Error
}

func (postgresDialect) SkipLockedClause() clause.Expression {
	return clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}
}

func (postgresDialect) OctetLengthExpr(col string) string {
	return "OCTET_LENGTH(COALESCE(" + col + ",''))"
}

// GooseSessionLocker 返回按当前 schema 隔离的 PostgreSQL session 级迁移锁：
// 同 schema 多实例并发迁移严格互斥；不同隔离 schema（如并行测试/多租户）互不阻塞。
func (postgresDialect) GooseSessionLocker(ctx context.Context, db *gorm.DB) (lock.SessionLocker, error) {
	schemaName := "public"
	if db != nil {
		var current string
		if err := db.WithContext(ctx).Raw(`SELECT COALESCE(current_schema(), 'public')`).Scan(&current).Error; err == nil && strings.TrimSpace(current) != "" {
			schemaName = strings.TrimSpace(current)
		}
	}
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte("mfncanvas:goose:" + schemaName))
	return lock.NewPostgresSessionLocker(
		lock.WithLockID(int64(hasher.Sum64())),
		lock.WithLockTimeout(1, 120),
	)
}

func (postgresDialect) MigrationFS() (fs.FS, error) {
	return migrations.FSForDialect("postgres")
}

// EnsureDatabase 在目标 PostgreSQL 库尚不存在时自动建空库（首次迁移前置；兼容 TCP 与 Unix Socket DSN）。
func (postgresDialect) EnsureDatabase(dsn string) error {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return err
	}
	target := strings.TrimSpace(cfg.Database)
	if target == "" {
		return nil
	}
	ctx, cancel := kernel.BoundedContext(30 * time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err == nil {
		_ = conn.Close(ctx)
		return nil
	}
	if !isPostgresError(err, "3D000") {
		return err
	}
	maintenance := cfg.Copy()
	maintenance.Database = "postgres"
	if strings.EqualFold(target, "postgres") {
		maintenance.Database = "template1"
	}
	conn, err = pgx.ConnectConfig(ctx, maintenance)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{target}.Sanitize(), pgx.QueryExecModeExec)
	if isPostgresError(err, "42P04") {
		return nil
	}
	return err
}

func isPostgresError(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
