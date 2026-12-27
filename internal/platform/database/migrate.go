package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"mfncanvas/internal/platform/database/migrations"

	"github.com/pressly/goose/v3"
	goosedb "github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
	"gorm.io/gorm"
)

const (
	schemaMetaTable          = "schema_meta"
	schemaMetaKeyBaselineSHA = "baseline_sha256"
)

// ErrMigrationPending 表示数据库尚未迁移到嵌入迁移集合的最新版本，或基线 SQL 指纹不匹配。
var ErrMigrationPending = errors.New("database migration pending")

// MigrationStatus 是面向 CLI/测试的迁移状态视图。
type MigrationStatus struct {
	Version   int64
	Source    string
	State     string
	AppliedAt time.Time
}

// preflightFingerprint 在执行迁移/回滚前只读校验目标库兼容性，并返回当前已应用的迁移版本号：
//   - 未初始化库（current==0）必须是纯空 schema，否则拒绝覆盖；
//   - current > latest（数据库版本高于当前程序）只读拒绝；
//   - 0 < current <= latest 时校验 schema_meta.baseline_sha256 与嵌入 00001_init.sql 指纹一致（兼容未来 v2+ 增量升级）；
//   - 不匹配时只读返回 ErrMigrationPending，绝不修改或清空原库。
func preflightFingerprint(ctx context.Context, db *gorm.DB, dialect Dialect) (int64, error) {
	return preflightFingerprintAgainst(ctx, db, dialect, migrations.LatestVersion())
}

func preflightFingerprintAgainst(ctx context.Context, db *gorm.DB, dialect Dialect, latest int64) (int64, error) {
	db = db.WithContext(ctx)
	hasVersionTable, err := currentSchemaHasTable(db, goose.DefaultTablename)
	if err != nil {
		return 0, err
	}
	var current int64
	if hasVersionTable {
		if err := db.Table(goose.DefaultTablename).Select("COALESCE(MAX(version_id),0)").Where("is_applied = ?", true).Scan(&current).Error; err != nil {
			return 0, err
		}
	}
	incompatible := func(detail string) error {
		return fmt.Errorf("%w: current=%d latest=%d，开发基线不匹配（%s），请保留原库并在新空库重建",
			ErrMigrationPending, current, latest, detail)
	}
	if current == 0 {
		tables, err := currentSchemaTables(db)
		if err != nil {
			return 0, err
		}
		for _, table := range tables {
			if table != goose.DefaultTablename {
				return 0, incompatible("存在未版本化业务表 " + table)
			}
		}
		return 0, nil
	}
	if current > latest {
		return current, incompatible("数据库版本高于当前程序")
	}
	wantFP, err := migrations.BaselineSQLFingerprint(dialect.Name())
	if err != nil {
		return current, err
	}
	gotFP, found, err := readBaselineFingerprint(db)
	if err != nil {
		return current, err
	}
	if !found || gotFP != wantFP {
		return current, incompatible("baseline_sha256 指纹不一致")
	}
	return current, nil
}

func currentSchemaTables(db *gorm.DB) ([]string, error) {
	var tables []string
	err := db.Raw(`SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY table_name`).Scan(&tables).Error
	return tables, err
}

func currentSchemaHasTable(db *gorm.DB, name string) (bool, error) {
	var count int64
	err := db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' AND table_name = ?`, name).Scan(&count).Error
	return count > 0, err
}

func readBaselineFingerprint(db *gorm.DB) (string, bool, error) {
	exists, err := currentSchemaHasTable(db, schemaMetaTable)
	if err != nil || !exists {
		return "", false, err
	}
	var value string
	err = db.Raw(`SELECT value FROM schema_meta WHERE key = ? LIMIT 1`, schemaMetaKeyBaselineSHA).Scan(&value).Error
	if err != nil {
		return "", false, err
	}
	value = strings.TrimSpace(value)
	return value, value != "", nil
}

const statementTimeoutResetTimeout = 5 * time.Second

// statementTimeoutSessionLocker 在迁移会话锁生效期间将当前连接的 statement_timeout 置为 0，
// 避免大表 DDL/建索引继承运行期 15s 超时；解锁归还连接池前以 5s 独立超时执行 RESET statement_timeout
// 恢复连接启动超时，失败时强制销毁物理连接，避免 statement_timeout = 0 或未释放锁污染连接池。
type statementTimeoutSessionLocker struct {
	inner   lock.SessionLocker
	resetFn func(context.Context, *sql.Conn) error
}

func (l statementTimeoutSessionLocker) resetStatementTimeout(ctx context.Context, conn *sql.Conn) error {
	resetCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), statementTimeoutResetTimeout)
	defer cancel()
	if l.resetFn != nil {
		return l.resetFn(resetCtx, conn)
	}
	_, err := conn.ExecContext(resetCtx, "RESET statement_timeout")
	return err
}

func (l statementTimeoutSessionLocker) SessionLock(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, "SET statement_timeout = 0"); err != nil {
		return fmt.Errorf("禁用迁移会话 statement_timeout 失败: %w", err)
	}
	if l.inner != nil {
		if err := l.inner.SessionLock(ctx, conn); err != nil {
			if resetErr := l.resetStatementTimeout(ctx, conn); resetErr != nil {
				discardConn(conn)
			}
			return err
		}
	}
	return nil
}

func (l statementTimeoutSessionLocker) SessionUnlock(ctx context.Context, conn *sql.Conn) error {
	var unlockErr error
	if l.inner != nil {
		unlockErr = l.inner.SessionUnlock(ctx, conn)
	}
	resetErr := l.resetStatementTimeout(ctx, conn)
	if unlockErr != nil || resetErr != nil {
		discardConn(conn)
	}
	return errors.Join(unlockErr, resetErr)
}

// baselineFingerprintStore 包装 goose 原生版本表仓储，在应用 v1 基线迁移写入 goose_db_version 的同一事务内
// 原子写入 schema_meta.baseline_sha256，防止建表提交后指纹缺失导致库处于不可启动的半初始化态。
type baselineFingerprintStore struct {
	goosedb.Store
	fingerprint string
}

func (s baselineFingerprintStore) Insert(ctx context.Context, db goosedb.DBTxConn, req goosedb.InsertRequest) error {
	if err := s.Store.Insert(ctx, db, req); err != nil {
		return err
	}
	if req.Version != 1 || s.fingerprint == "" {
		return nil
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO schema_meta (key, value, updated_at) VALUES ($1, $2, $3) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		schemaMetaKeyBaselineSHA, s.fingerprint, time.Now().UTC(),
	); err != nil {
		return fmt.Errorf("同事务写入 baseline_sha256 失败: %w", err)
	}
	return nil
}

func newProvider(ctx context.Context, db *gorm.DB, checkPreflight bool) (*goose.Provider, Dialect, error) {
	dialect, err := dialectForDB(db)
	if err != nil {
		return nil, nil, err
	}
	if checkPreflight {
		if _, err := preflightFingerprint(ctx, db, dialect); err != nil {
			return nil, nil, err
		}
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	migFS, err := dialect.MigrationFS()
	if err != nil {
		return nil, nil, err
	}
	rawStore, err := goosedb.NewStore(dialect.GooseDialect(), goose.DefaultTablename)
	if err != nil {
		return nil, nil, err
	}
	fp, err := migrations.BaselineSQLFingerprint(dialect.Name())
	if err != nil {
		return nil, nil, err
	}
	store := baselineFingerprintStore{Store: rawStore, fingerprint: fp}
	locker, err := dialect.GooseSessionLocker(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	options := []goose.ProviderOption{
		goose.WithDisableGlobalRegistry(true),
		goose.WithStore(store),
		goose.WithSessionLocker(statementTimeoutSessionLocker{inner: locker}),
	}
	provider, err := goose.NewProvider(goose.DialectCustom, sqlDB, migFS, options...)
	if err != nil {
		return nil, nil, err
	}
	return provider, dialect, nil
}

// Up 按版本升序执行全部待应用迁移；v1 基线迁移在同一事务内原子写入 schema_meta.baseline_sha256。
func Up(ctx context.Context, db *gorm.DB) error {
	provider, _, err := newProvider(ctx, db, true)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

// UpTo 执行迁移直到指定版本（包含）；v1 基线迁移在同一事务内原子写入 schema_meta.baseline_sha256。
func UpTo(ctx context.Context, db *gorm.DB, version int64) error {
	provider, _, err := newProvider(ctx, db, true)
	if err != nil {
		return err
	}
	_, err = provider.UpTo(ctx, version)
	return err
}

// Down 回滚当前最新已应用的一个版本。
func Down(ctx context.Context, db *gorm.DB) error {
	provider, _, err := newProvider(ctx, db, true)
	if err != nil {
		return err
	}
	_, err = provider.Down(ctx)
	return err
}

// DownTo 回滚到指定版本（不包含目标版本，target=0 清空全部）。
func DownTo(ctx context.Context, db *gorm.DB, version int64) error {
	provider, _, err := newProvider(ctx, db, true)
	if err != nil {
		return err
	}
	_, err = provider.DownTo(ctx, version)
	return err
}

// Status 返回每个迁移版本的应用状态。
func Status(ctx context.Context, db *gorm.DB) ([]MigrationStatus, error) {
	provider, _, err := newProvider(ctx, db, true)
	if err != nil {
		return nil, err
	}
	items, err := provider.Status(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]MigrationStatus, 0, len(items))
	for _, item := range items {
		source := ""
		version := int64(0)
		if item.Source != nil {
			source = item.Source.Path
			version = item.Source.Version
		}
		if source == "" {
			source = fmt.Sprintf("%05d_migration.sql", version)
		}
		result = append(result, MigrationStatus{
			Version:   version,
			Source:    source,
			State:     string(item.State),
			AppliedAt: item.AppliedAt,
		})
	}
	return result, nil
}

// CurrentVersion 只读返回当前数据库版本；未初始化时返回 0 而不创建 goose_db_version 表。
func CurrentVersion(ctx context.Context, db *gorm.DB) (int64, error) {
	dialect, err := dialectForDB(db)
	if err != nil {
		return 0, err
	}
	return preflightFingerprint(ctx, db, dialect)
}

// LatestVersion 返回嵌入迁移集合的最新版本号。
func LatestVersion() (int64, error) {
	return migrations.LatestVersion(), nil
}

// EnsureUpToDate 供 bootstrap 启动时只读校验数据库是否已迁移到最新版本且基线 SQL 指纹一致（单次预检，无重复查库）。
func EnsureUpToDate(ctx context.Context, db *gorm.DB) error {
	dialect, err := dialectForDB(db)
	if err != nil {
		return err
	}
	current, err := preflightFingerprint(ctx, db, dialect)
	if err != nil {
		return err
	}
	latest := migrations.LatestVersion()
	if current != latest {
		return fmt.Errorf("%w: current=%d latest=%d, run `go run ./cmd/migrate up`", ErrMigrationPending, current, latest)
	}
	return nil
}
