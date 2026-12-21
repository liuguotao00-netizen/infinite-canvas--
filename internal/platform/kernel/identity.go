package kernel

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

func Now() string {
	return time.Now().Format(time.RFC3339)
}

func PrefixedID(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

func FirstNonBlankRaw(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

const (
	MsgLoginRequired = "请先登录"
)
