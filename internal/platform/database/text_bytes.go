package database

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// OctetLengthExpr 返回 PostgreSQL 计算文本列 UTF-8 字节长度的标准表达式。
func OctetLengthExpr(col string) string {
	return "OCTET_LENGTH(COALESCE(" + col + ",''))"
}

// TextBytesExpr 返回按数据库方言计算 UTF-8 文本总字节数的 SQL 表达式。
func TextBytesExpr(db *gorm.DB, columns ...string) string {
	d, err := dialectForDB(db)
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		if err == nil {
			parts = append(parts, d.OctetLengthExpr(column))
		} else {
			parts = append(parts, OctetLengthExpr(column))
		}
	}
	return strings.Join(parts, "+")
}

// IsUniqueViolation 判断错误是否为 PostgreSQL 唯一约束冲突（SQLSTATE 23505）或 GORM 重复键错误。
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
