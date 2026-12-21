package service

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
)

func StringField(values map[string]any, key string) string {
	value, ok := values[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func dedupeStrings(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		value = cleanPlainLogText(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func cleanPlainLogText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = html.UnescapeString(value)
	value = htmlTagPattern.ReplaceAllString(value, " ")
	value = redactSecretsInPlainText(value)
	value = longDataURLPattern.ReplaceAllString(value, "[redacted image data]")
	value = longBase64TextPattern.ReplaceAllString(value, `"[redacted large base64/string]"`)
	value = whitespacePattern.ReplaceAllString(value, " ")
	value = strings.TrimSpace(value)
	return TruncateLogText(value, ApiLogErrorTextLimit)
}

func RedactLargePlainLogText(value string) string {
	value = redactSecretsInPlainText(value)
	value = longDataURLPattern.ReplaceAllString(value, "[redacted image data]")
	value = longBase64TextPattern.ReplaceAllString(value, `"[redacted large base64/string]"`)
	return strings.TrimSpace(value)
}

func redactSecretsInPlainText(value string) string {
	if value == "" {
		return value
	}
	value = urlUserInfoPattern.ReplaceAllString(value, "$1[REDACTED]@")
	value = signedQueryPattern.ReplaceAllString(value, "$1[REDACTED]")
	value = bearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
	value = secretTextPattern.ReplaceAllString(value, "$1: [REDACTED]")
	return value
}

func RedactLogURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	return redactSecretsInPlainText(raw)
}

func RedactLogText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var payload any
	if json.Unmarshal([]byte(raw), &payload) == nil {
		redactSecrets(&payload)
		if encoded, err := json.Marshal(payload); err == nil {
			return string(encoded)
		}
	}
	return redactSecretsInPlainText(raw)
}

func redactSecrets(value *any) {
	switch typed := (*value).(type) {
	case map[string]any:
		for key, item := range typed {
			if secretKeyPattern.MatchString(strings.TrimSpace(key)) {
				typed[key] = "[REDACTED]"
				continue
			}
			if text, ok := item.(string); ok {
				typed[key] = redactSecretsInPlainText(text)
				continue
			}
			redactSecrets(&item)
			typed[key] = item
		}
	case []any:
		for index, item := range typed {
			if text, ok := item.(string); ok {
				typed[index] = redactSecretsInPlainText(text)
				continue
			}
			redactSecrets(&item)
			typed[index] = item
		}
	case string:
		*value = redactSecretsInPlainText(typed)
	}
}

func redactLargeLogStrings(value *any) {
	redactLargeAndSecrets(value)
}

func redactLargeAndSecrets(value *any) {
	switch typed := (*value).(type) {
	case map[string]any:
		for key, item := range typed {
			if secretKeyPattern.MatchString(strings.TrimSpace(key)) {
				typed[key] = "[REDACTED]"
				continue
			}
			if text, ok := item.(string); ok {
				if IsLargeLogString(text) {
					typed[key] = fmt.Sprintf("[redacted large string len=%d]", len(text))
					continue
				}
				typed[key] = redactSecretsInPlainText(text)
				continue
			}
			redactLargeAndSecrets(&item)
			typed[key] = item
		}
	case []any:
		for index, item := range typed {
			if text, ok := item.(string); ok {
				if IsLargeLogString(text) {
					typed[index] = fmt.Sprintf("[redacted large string len=%d]", len(text))
					continue
				}
				typed[index] = redactSecretsInPlainText(text)
				continue
			}
			redactLargeAndSecrets(&item)
			typed[index] = item
		}
	}
}

func IsLargeLogString(value string) bool {
	if strings.HasPrefix(value, "data:image/") {
		return true
	}
	return len(value) >= 512 && looksLikeLogBase64(value)
}

func looksLikeLogBase64(value string) bool {
	for _, char := range value[:min(len(value), 256)] {
		if !(char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '+' || char == '/' || char == '=') {
			return false
		}
	}
	return true
}

func looksLikeSuccessfulLogText(value string) bool {
	lower := strings.ToLower(value)
	return !strings.Contains(lower, "error") &&
		!strings.Contains(lower, "failed") &&
		!strings.Contains(lower, "fail") &&
		!strings.Contains(lower, "timeout") &&
		!strings.Contains(lower, "stream_read_error") &&
		!strings.Contains(lower, "502") &&
		!strings.Contains(lower, "500") &&
		!strings.Contains(lower, "429") &&
		!strings.Contains(lower, "401") &&
		!strings.Contains(lower, "403")
}

func TruncateLogText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || len(value) <= limit {
		return value
	}
	var builder strings.Builder
	size := 0
	for _, char := range value {
		charSize := len(string(char))
		if size+charSize > limit {
			break
		}
		builder.WriteRune(char)
		size += charSize
	}
	return builder.String() + "\n... [truncated]"
}
