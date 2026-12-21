package service

import (
	"strings"
)

func NormalizeBillingResolution(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	trimmed := strings.TrimSuffix(lower, "p")
	if trimmed != lower && trimmed != "" {
		return trimmed + "p"
	}
	return value
}
