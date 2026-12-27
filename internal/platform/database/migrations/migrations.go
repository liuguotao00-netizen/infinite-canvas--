// Package migrations 嵌入按数据库方言分目录组织的 Goose 原生 SQL 迁移文件。
// 禁止在任何包中使用 goose 全局 init 注册副作用；database 包通过 FSForDialect 显式加载。
package migrations

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed postgres/*.sql
var postgresFS embed.FS

// LatestVersion 返回当前嵌入迁移集合的最新版本号；正式发布冻结基线后新增迁移须递增。
func LatestVersion() int64 {
	return 1
}

// FSForDialect 返回指定数据库方言的原生 SQL 迁移只读文件系统。
func FSForDialect(dialect string) (fs.FS, error) {
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "postgres":
		return fs.Sub(postgresFS, "postgres")
	default:
		return nil, fmt.Errorf("不支持的数据库迁移方言: %q", dialect)
	}
}

// BaselineSQLFingerprint 计算指定方言 00001_init.sql 的规范 SHA-256 指纹（小写 64 位 hex）。
// 启动与迁移预检用其验证目标库是否基于当前开发基线建表，不匹配时只读拒绝并保留原库。
func BaselineSQLFingerprint(dialect string) (string, error) {
	sub, err := FSForDialect(dialect)
	if err != nil {
		return "", err
	}
	raw, err := fs.ReadFile(sub, "00001_init.sql")
	if err != nil {
		return "", fmt.Errorf("读取 00001_init.sql 失败: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// BaselineUpSQL 返回指定方言 00001_init.sql 中 -- +goose Up 段的纯 SQL（不含 -- +goose Down），
// 供测试隔离 schema 单次多语句建表使用，保持与 Goose 迁移字节级同源。
func BaselineUpSQL(dialect string) (string, error) {
	sub, err := FSForDialect(dialect)
	if err != nil {
		return "", err
	}
	raw, err := fs.ReadFile(sub, "00001_init.sql")
	if err != nil {
		return "", fmt.Errorf("读取 00001_init.sql 失败: %w", err)
	}
	upSQL, _, _ := strings.Cut(string(raw), "-- +goose Down")
	return upSQL, nil
}
