package database

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

// DateStringRange 将 YYYY-MM-DD 日期字符串转换为 [start, nextDay) 半开区间边界，
// 供 varchar(RFC3339) 时间列执行索引友好的范围过滤（col >= start AND col < nextDay），替代破坏索引的 SUBSTR(col, 1, 10)。
func DateStringRange(day string) (string, string, bool) {
	day = strings.TrimSpace(day)
	if len(day) != 10 {
		return "", "", false
	}
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		return "", "", false
	}
	return day, parsed.AddDate(0, 0, 1).Format("2006-01-02"), true
}

// CreatedRange 为白名单时间列追加 [from, to) 半开区间过滤条件。
func CreatedRange(query *gorm.DB, column string, from, to time.Time) *gorm.DB {
	if query == nil {
		return nil
	}
	switch column {
	case "created_at", "api_call_logs.created_at":
	default:
		return query.Where("1 = 0")
	}
	switch {
	case !from.IsZero() && !to.IsZero():
		return query.Where(column+" >= ? AND "+column+" < ?", from, to)
	case !from.IsZero():
		return query.Where(column+" >= ?", from)
	case !to.IsZero():
		return query.Where(column+" < ?", to)
	default:
		return query
	}
}
