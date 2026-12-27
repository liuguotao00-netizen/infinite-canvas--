package kernel

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// NewID 生成唯一标识符。
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// FirstNonEmpty 返回第一个非空字符串。
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// DefaultString 返回非空值或回退值。
func DefaultString(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// ClampInt64 将正整数限制在 [min,max]；<=0 时返回 fallback，供配置与配额归一化复用。
func ClampInt64(value, min, max, fallback int64) int64 {
	if value <= 0 {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

// ClampInt 是 ClampInt64 的 int 版本。
func ClampInt(value, min, max, fallback int) int {
	return int(ClampInt64(int64(value), int64(min), int64(max), int64(fallback)))
}

// TruncateRunes 按 Unicode 字符数截断字符串；limit <= 0 时返回原字符串。
func TruncateRunes(value string, limit int) string {
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
