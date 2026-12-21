// Package migrations 是 goose 迁移集合的唯一显式注册点。
// 禁止在业务包中使用 goose 全局 init 注册副作用；database 包通过 ForDialect 获取迁移集合。
package migrations

import (
	"strings"

	"github.com/pressly/goose/v3"
)

// LatestVersion 返回当前嵌入迁移集合的最新版本号；新增迁移必须同步递增。
// 00001 已冻结为 SQLite + PostgreSQL 的最终 schema（含 owner_key），不再保留旧数据迁移脚本。
func LatestVersion() int64 {
	return 1
}

// ForDialect 按数据库方言返回显式注册的 goose Go migrations（仅 sqlite/postgres）。
func ForDialect(dialect string) []*goose.Migration {
	normalized := normalizeDialect(dialect)
	return []*goose.Migration{
		newInitMigration(normalized),
	}
}

func normalizeDialect(dialect string) string {
	if strings.EqualFold(strings.TrimSpace(dialect), "postgres") {
		return "postgres"
	}
	return "sqlite"
}
