package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"mfncanvas/internal/platform/observability"
)

const (
	defaultSlowQueryThreshold = 200 * time.Millisecond
	maxSanitizedSQLLength     = 1024
)

// slogGormLogger 将 GORM 查询日志接入结构化 slog，并在日志出口脱敏全部 SQL 字面量参数值。
// 默认级别为 Warn：正常快速查询不调用 fc() 渲染 SQL，仅在慢查询（>200ms）或非 RecordNotFound 错误时记录。
type slogGormLogger struct {
	logger        *slog.Logger
	slowThreshold time.Duration
	level         gormlogger.LogLevel
}

func newSlogGormLogger(slowThreshold time.Duration) *slogGormLogger {
	if slowThreshold <= 0 {
		slowThreshold = defaultSlowQueryThreshold
	}
	return &slogGormLogger{
		slowThreshold: slowThreshold,
		level:         gormlogger.Warn,
	}
}

func (l *slogGormLogger) effectiveLogger() *slog.Logger {
	if l != nil && l.logger != nil {
		return l.logger
	}
	return slog.Default()
}

func (l *slogGormLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	copied := *l
	copied.level = level
	return &copied
}

func (l *slogGormLogger) Info(ctx context.Context, msg string, data ...any) {
	if l.level < gormlogger.Info {
		return
	}
	l.effectiveLogger().InfoContext(ctx, "gorm info",
		"message", observability.RedactString(fmt.Sprintf(msg, data...)),
	)
}

func (l *slogGormLogger) Warn(ctx context.Context, msg string, data ...any) {
	if l.level < gormlogger.Warn {
		return
	}
	l.effectiveLogger().WarnContext(ctx, "gorm warn",
		"message", observability.RedactString(fmt.Sprintf(msg, data...)),
	)
}

func (l *slogGormLogger) Error(ctx context.Context, msg string, data ...any) {
	if l.level < gormlogger.Error {
		return
	}
	l.effectiveLogger().ErrorContext(ctx, "gorm error",
		"message", observability.RedactString(fmt.Sprintf(msg, data...)),
	)
}

func (l *slogGormLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.level <= gormlogger.Silent {
		return
	}
	elapsed := time.Since(begin)
	durationMS := float64(elapsed.Microseconds()) / 1000.0
	switch {
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound) && l.level >= gormlogger.Error:
		rawSQL, rows := fc()
		l.effectiveLogger().ErrorContext(ctx, "gorm query error",
			"duration_ms", durationMS,
			"rows", rows,
			"sql", sanitizeSQL(rawSQL),
			"err", err,
		)
	case l.slowThreshold > 0 && elapsed >= l.slowThreshold && l.level >= gormlogger.Warn:
		rawSQL, rows := fc()
		l.effectiveLogger().WarnContext(ctx, "gorm slow query",
			"duration_ms", durationMS,
			"threshold_ms", float64(l.slowThreshold.Microseconds())/1000.0,
			"rows", rows,
			"sql", sanitizeSQL(rawSQL),
		)
	case l.level >= gormlogger.Info:
		rawSQL, rows := fc()
		l.effectiveLogger().DebugContext(ctx, "gorm query",
			"duration_ms", durationMS,
			"rows", rows,
			"sql", sanitizeSQL(rawSQL),
		)
	}
}

// sanitizeSQL 将 SQL 中的字符串字面量、美元引号正文、十六进制与数字字面量统一替换为占位符 ?，
// 仅保留脱敏后的 SQL 模板并限制长度，杜绝密码、令牌、手机号或大字段正文进入慢查询日志。
func sanitizeSQL(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(raw), maxSanitizedSQLLength))

	n := len(raw)
	i := 0
	prevSpace := false
	prevIdent := false

	writeSpace := func() {
		if b.Len() > 0 && !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
			prevIdent = false
		}
	}

	for i < n {
		ch := raw[i]

		// 折叠空白字符。
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			writeSpace()
			i++
			continue
		}

		// 处理 PostgreSQL 转义字符串前缀 E'...' / e'...'，去掉前缀仅输出单个 ?。
		if (ch == 'E' || ch == 'e') && !prevIdent && i+1 < n && raw[i+1] == '\'' {
			i = skipSingleQuoted(raw, i+1, true)
			b.WriteByte('?')
			prevSpace = false
			prevIdent = false
			continue
		}

		// 普通单引号字符串字面量 '...'。
		if ch == '\'' {
			i = skipSingleQuoted(raw, i, false)
			b.WriteByte('?')
			prevSpace = false
			prevIdent = false
			continue
		}

		// 双引号标识符（表名/列名）原样保留。
		if ch == '"' {
			start := i
			i++
			for i < n {
				if raw[i] == '"' {
					i++
					if i < n && raw[i] == '"' {
						i++
						continue
					}
					break
				}
				i++
			}
			b.WriteString(raw[start:i])
			prevSpace = false
			prevIdent = true
			continue
		}

		// PostgreSQL 美元引号字面量 $$...$$ 或 $tag$...$tag$（不匹配 $1 位置占位符）。
		if ch == '$' {
			if end, ok := skipDollarQuoted(raw, i); ok {
				i = end
				b.WriteByte('?')
				prevSpace = false
				prevIdent = false
				continue
			}
		}

		// 独立数字字面量（非标识符后缀，如 v2/col1/$1 保持原样）。
		if isASCIIDigit(ch) && !prevIdent {
			i = skipNumericLiteral(raw, i)
			b.WriteByte('?')
			prevSpace = false
			prevIdent = false
			continue
		}

		b.WriteByte(ch)
		prevSpace = false
		prevIdent = isSQLIdentByte(ch)
		i++
	}

	cleaned := strings.TrimSpace(observability.RedactString(b.String()))
	if len(cleaned) <= maxSanitizedSQLLength {
		return cleaned
	}
	return truncateUTF8(cleaned, maxSanitizedSQLLength) + "...(truncated)"
}

func skipSingleQuoted(s string, start int, allowBackslash bool) int {
	n := len(s)
	i := start + 1
	for i < n {
		if allowBackslash && s[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if s[i] == '\'' {
			if i+1 < n && s[i+1] == '\'' {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return n
}

func skipDollarQuoted(s string, start int) (int, bool) {
	n := len(s)
	j := start + 1
	if j < n && isASCIIDigit(s[j]) {
		return start, false
	}
	for j < n && s[j] != '$' {
		if !isSQLIdentByte(s[j]) || s[j] == '$' {
			return start, false
		}
		j++
	}
	if j >= n || s[j] != '$' {
		return start, false
	}
	tag := s[start : j+1]
	if end := strings.Index(s[j+1:], tag); end >= 0 {
		return j + 1 + end + len(tag), true
	}
	return n, true
}

func skipNumericLiteral(s string, start int) int {
	n := len(s)
	i := start
	if i+1 < n && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		i += 2
		for i < n && isHexDigit(s[i]) {
			i++
		}
		return i
	}
	for i < n && isASCIIDigit(s[i]) {
		i++
	}
	if i < n && s[i] == '.' {
		i++
		for i < n && isASCIIDigit(s[i]) {
			i++
		}
	}
	if i < n && (s[i] == 'e' || s[i] == 'E') {
		k := i + 1
		if k < n && (s[k] == '+' || s[k] == '-') {
			k++
		}
		if k < n && isASCIIDigit(s[k]) {
			i = k
			for i < n && isASCIIDigit(s[i]) {
				i++
			}
		}
	}
	return i
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isHexDigit(b byte) bool {
	return isASCIIDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isSQLIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || isASCIIDigit(b) || b == '_' || b == '$'
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	idx := maxBytes
	for idx > 0 && (s[idx]&0xC0) == 0x80 {
		idx--
	}
	return s[:idx]
}
