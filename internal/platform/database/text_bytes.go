package database

import (
	"strings"

	"gorm.io/gorm"
)

// TextBytesExpr 返回按数据库方言计算 UTF-8 文本字节数的 SQL 表达式。
// SQLite 的 LENGTH(text) 返回字符数，必须先 CAST 为 BLOB 才能得到与 Go len([]byte) 一致的字节数。
func TextBytesExpr(db *gorm.DB, columns ...string) string {
	dialect := ""
	if db != nil && db.Dialector != nil {
		dialect = db.Dialector.Name()
	}
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		if dialect == "postgres" {
			parts = append(parts, "OCTET_LENGTH(COALESCE("+column+",''))")
		} else {
			parts = append(parts, "LENGTH(CAST(COALESCE("+column+",'') AS BLOB))")
		}
	}
	return strings.Join(parts, "+")
}
