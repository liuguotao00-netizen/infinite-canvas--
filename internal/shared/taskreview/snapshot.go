// Package taskreview 提供账单核对使用的任务只读投影类型。
// 仅包含任务生命周期与结算证据的有界字段，不暴露任务正文或凭据。
package taskreview

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

// UTCTimestamp 将 PostgreSQL timestamptz / 时间字符串在扫描边界统一归一化为 UTC RFC3339 字符串，
// 避免不同数据库连接会话时区产出不同文本导致 reviewVersion 漂移或字典序比较错位。
type UTCTimestamp string

// Scan 实现 sql.Scanner，将 time.Time / string / []byte 统一格式化为 UTC RFC3339。
func (u *UTCTimestamp) Scan(src any) error {
	switch value := src.(type) {
	case nil:
		*u = ""
		return nil
	case time.Time:
		if value.IsZero() {
			*u = ""
		} else {
			*u = UTCTimestamp(value.UTC().Format(time.RFC3339))
		}
		return nil
	case string:
		*u = UTCTimestamp(normalizeTimestamp(value))
		return nil
	case []byte:
		*u = UTCTimestamp(normalizeTimestamp(string(value)))
		return nil
	default:
		return fmt.Errorf("taskreview: unsupported timestamp scan type %T", src)
	}
}

// Value 实现 driver.Valuer。
func (u UTCTimestamp) Value() (driver.Value, error) {
	return string(u), nil
}

// String 返回规范化后的 UTC RFC3339 字符串。
func (u UTCTimestamp) String() string {
	return normalizeTimestamp(string(u))
}

func normalizeTimestamp(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999-07",
		"2006-01-02 15:04:05-07",
	} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return raw
}

// Snapshot 是 generation 表所有者提供给 billing 核对的只读任务投影。
type Snapshot struct {
	ID                     string       `gorm:"column:id"`
	UserID                 string       `gorm:"column:user_id"`
	Status                 string       `gorm:"column:status"`
	ProviderRequestID      string       `gorm:"column:provider_request_id"`
	SettlementEvidenceJSON string       `gorm:"column:settlement_evidence_json"`
	BillingOrderID         string       `gorm:"column:billing_order_id"`
	ExecutionKind          string       `gorm:"column:execution_kind"`
	UpdatedAt              UTCTimestamp `gorm:"column:updated_at"`
}
