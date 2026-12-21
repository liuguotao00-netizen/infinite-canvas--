package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database/migrations"

	"github.com/gofrs/flock"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"gorm.io/gorm"
)

// ErrMigrationPending 表示数据库尚未迁移到嵌入迁移集合的最新版本。
var ErrMigrationPending = errors.New("database migration pending")

// MigrationStatus 是面向 CLI/测试的迁移状态视图。
type MigrationStatus struct {
	Version   int64
	Source    string
	State     string
	AppliedAt time.Time
}

func gooseDialectFor(db *gorm.DB) (goose.Dialect, string, error) {
	switch Dialect(db) {
	case "postgres":
		return goose.DialectPostgres, "postgres", nil
	case "sqlite", "":
		return goose.DialectSQLite3, "sqlite", nil
	default:
		return "", "", fmt.Errorf("unsupported database dialect: %s", Dialect(db))
	}
}

func newProvider(db *gorm.DB) (*goose.Provider, error) {
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	dialect, dialectName, err := gooseDialectFor(db)
	if err != nil {
		return nil, err
	}
	options := []goose.ProviderOption{
		goose.WithGoMigrations(migrations.ForDialect(dialectName)...),
		goose.WithDisableGlobalRegistry(true),
	}
	if dialectName == "postgres" {
		// PostgreSQL 使用 goose 官方 session 级 advisory lock，保证多实例并发迁移互斥。
		sessionLocker, lockerErr := lock.NewPostgresSessionLocker()
		if lockerErr != nil {
			return nil, lockerErr
		}
		options = append(options, goose.WithSessionLocker(sessionLocker))
	}
	// 显式传入迁移集合并禁用 goose 全局注册表，避免任何 init 副作用与包间隐式耦合。
	return goose.NewProvider(dialect, sqlDB, nil, options...)
}

// sqliteMigrationLockPath 返回 SQLite 跨进程迁移锁文件路径（DATA_DIR/.migrate.lock）。
// 未加载配置（例如单元测试直接调用迁移）时退回系统临时目录，避免在源码包目录生成 data/ 锁文件。
func sqliteMigrationLockPath() string {
	dir := strings.TrimSpace(config.Cfg.DataDir)
	if dir == "" {
		return filepath.Join(os.TempDir(), "mfncanvas-migrate.lock")
	}
	return filepath.Join(dir, ".migrate.lock")
}

// withMigrationLock 在 SQLite 上以文件锁保证跨进程迁移互斥；PostgreSQL 锁由 goose session locker 处理。
func withMigrationLock(ctx context.Context, db *gorm.DB, fn func() error) error {
	if Dialect(db) == "postgres" {
		return fn()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	path := sqliteMigrationLockPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建迁移锁目录失败: %w", err)
	}
	fileLock := flock.New(path)
	locked, err := fileLock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return fmt.Errorf("获取 SQLite 迁移锁失败: %w", err)
	}
	if !locked {
		return fmt.Errorf("等待 SQLite 迁移锁超时: %w", ctx.Err())
	}
	defer func() { _ = fileLock.Unlock() }()
	return fn()
}

// Up 按版本升序执行全部待应用迁移（每个版本在 goose 事务内执行）。
func Up(ctx context.Context, db *gorm.DB) error {
	return withMigrationLock(ctx, db, func() error {
		provider, err := newProvider(db)
		if err != nil {
			return err
		}
		_, err = provider.Up(ctx)
		return err
	})
}

// UpTo 执行迁移直到指定版本（包含）。
func UpTo(ctx context.Context, db *gorm.DB, version int64) error {
	return withMigrationLock(ctx, db, func() error {
		provider, err := newProvider(db)
		if err != nil {
			return err
		}
		_, err = provider.UpTo(ctx, version)
		return err
	})
}

// Down 回滚当前最新已应用的一个版本。
func Down(ctx context.Context, db *gorm.DB) error {
	return withMigrationLock(ctx, db, func() error {
		provider, err := newProvider(db)
		if err != nil {
			return err
		}
		_, err = provider.Down(ctx)
		return err
	})
}

// DownTo 回滚到指定版本（不包含目标版本，target=0 清空全部）。
func DownTo(ctx context.Context, db *gorm.DB, version int64) error {
	return withMigrationLock(ctx, db, func() error {
		provider, err := newProvider(db)
		if err != nil {
			return err
		}
		_, err = provider.DownTo(ctx, version)
		return err
	})
}

// Status 返回每个迁移版本的应用状态。
func Status(ctx context.Context, db *gorm.DB) ([]MigrationStatus, error) {
	provider, err := newProvider(db)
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
			source = fmt.Sprintf("%05d_migration.go", version)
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

// CurrentVersion 只读返回当前数据库版本；未初始化时返回 0 而不创建 goose 版本表。
func CurrentVersion(ctx context.Context, db *gorm.DB) (int64, error) {
	if !db.WithContext(ctx).Migrator().HasTable(goose.DefaultTablename) {
		return 0, nil
	}
	provider, err := newProvider(db)
	if err != nil {
		return 0, err
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		if errors.Is(err, goose.ErrNoNextVersion) {
			return 0, nil
		}
		return 0, err
	}
	return version, nil
}

// LatestVersion 返回嵌入迁移集合的最新版本号。
func LatestVersion() (int64, error) {
	return migrations.LatestVersion(), nil
}

// EnsureUpToDate 供 bootstrap 启动时只读校验数据库是否已迁移到最新版本。
// 与迁移入口共用 SQLite 文件锁，避免并发迁移过程中读到中间状态。
func EnsureUpToDate(ctx context.Context, db *gorm.DB) error {
	var current, latest int64
	err := withMigrationLock(ctx, db, func() error {
		var readErr error
		current, readErr = CurrentVersion(ctx, db)
		if readErr != nil {
			return readErr
		}
		latest, readErr = LatestVersion()
		return readErr
	})
	if err != nil {
		return err
	}
	if current != latest {
		return fmt.Errorf("%w: current=%d latest=%d, run `go run ./cmd/migrate up`", ErrMigrationPending, current, latest)
	}
	return nil
}
