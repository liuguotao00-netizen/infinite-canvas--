// Package database 提供数据库连接、方言扩展口、事务锁辅助与 Goose 原生 SQL 版本化迁移封装。
package database

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// Open 按已注册数据库方言与 DSN 打开 GORM 连接（当前仅支持 postgres，传 sqlite 等未注册驱动直接拒绝）。
// 默认自动应用安全连接池上限、PostgreSQL 会话级超时保护与脱敏结构化慢查询日志。
func Open(driver, dsn string) (*gorm.DB, error) {
	return OpenWithPoolConfig(driver, dsn, resolvePoolConfig())
}

// OpenWithPoolConfig 允许调用方显式指定连接池与会话超时参数打开数据库连接（零值字段回退到安全默认值）。
func OpenWithPoolConfig(driver, dsn string, poolCfg PoolConfig) (*gorm.DB, error) {
	dialect, err := lookupDialect(driver)
	if err != nil {
		return nil, err
	}
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, fmt.Errorf("数据库连接串不能为空")
	}
	if err := dialect.EnsureDatabase(dsn); err != nil {
		return nil, err
	}
	effectivePool := normalizePoolConfig(poolCfg)
	openDSN := dsn
	if dialect.Name() == "postgres" {
		openDSN, err = injectPostgresSessionTimeouts(dsn, effectivePool)
		if err != nil {
			return nil, err
		}
	}
	db, err := gorm.Open(dialect.OpenDialector(openDSN), &gorm.Config{
		Logger: newSlogGormLogger(defaultSlowQueryThreshold),
	})
	if err != nil {
		return nil, err
	}
	if err := ConfigurePool(db, effectivePool); err != nil {
		_ = Close(db)
		return nil, err
	}
	return db, nil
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
