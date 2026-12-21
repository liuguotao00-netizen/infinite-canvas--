// Package database 提供数据库连接、方言处理、事务与 goose 版本化迁移薄封装。
package database

import (
	"errors"
	"fmt"
	"mfncanvas/internal/platform/kernel"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/libtnb/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Open 按驱动与 DSN 打开 GORM 连接（仅 SQLite 与 PostgreSQL）。SQLite 自动补齐
// WAL/busy_timeout/immediate 参数；Postgres 在目标库不存在时自动创建空库（新环境首次迁移前置）。
func Open(driver, dsn string) (*gorm.DB, error) {
	driver = strings.ToLower(strings.TrimSpace(driver))
	if driver == "" {
		driver = "sqlite"
	}
	// 空路径会让 SQLite 把追加的查询参数当成文件名，污染当前工作目录。
	if driver == "sqlite" && strings.TrimSpace(strings.SplitN(dsn, "?", 2)[0]) == "" {
		return nil, fmt.Errorf("SQLite 数据库路径不能为空")
	}
	if driver == "sqlite" && dsn != ":memory:" {
		if dir := filepath.Dir(dsn); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
		path, query, _ := strings.Cut(dsn, "?")
		params, err := url.ParseQuery(query)
		if err != nil {
			return nil, err
		}
		params.Add("_pragma", "journal_mode(WAL)")
		params.Add("_pragma", "busy_timeout(5000)")
		params.Set("_txlock", "immediate")
		dsn = path + "?" + params.Encode()
	}
	if IsPostgresDriver(driver) {
		if err := ensurePostgresDatabase(dsn); err != nil {
			return nil, err
		}
	}
	db, err := gorm.Open(Dialector(driver, dsn), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	return db, nil
}

// Dialector 返回 GORM 方言实现。
func Dialector(driver, dsn string) gorm.Dialector {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "postgres":
		return postgres.Open(dsn)
	default:
		return sqlite.Open(dsn)
	}
}

// Dialect 返回规范化的方言名：sqlite/postgres。
func Dialect(db *gorm.DB) string {
	if db == nil || db.Dialector == nil {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(db.Dialector.Name()))
	if name == "postgres" {
		return "postgres"
	}
	return "sqlite"
}

// IsPostgresDriver 判断驱动名是否为 Postgres。
func IsPostgresDriver(driver string) bool {
	return strings.EqualFold(strings.TrimSpace(driver), "postgres")
}

// IsPostgres 判断 GORM 连接是否为 Postgres。
func IsPostgres(db *gorm.DB) bool {
	return Dialect(db) == "postgres"
}

// Close 关闭底层连接池。
func Close(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func ensurePostgresDatabase(dsn string) error {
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
