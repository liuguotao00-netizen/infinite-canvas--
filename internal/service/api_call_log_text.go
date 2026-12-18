package service

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"mfncanvas/internal/model"
)

const (
	apiLogRequestTextLimit  = 256 * 1024
	apiLogErrorTextLimit    = 16 * 1024
	apiLogResponseBodyLimit = 256 * 1024
)

var (
	htmlTagPattern        = regexp.MustCompile(`(?s)<[^>]+>`)
	whitespacePattern     = regexp.MustCompile(`\s+`)
	longDataURLPattern    = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=\r\n]{512,}`)
	longBase64TextPattern = regexp.MustCompile(`"[A-Za-z0-9+/=]{512,}"`)
	secretKeyPattern      = regexp.MustCompile(`(?i)^(?:authorization|proxy-authorization|cookie|set-cookie|api[_-]?key|apikey|x-api-key|x-goog-api-key|access[_-]?token|refresh[_-]?token|secret[_-]?key|secretaccesskey|sessiontoken|password|passwd|token|signature|private[_-]?key)$`)
	secretTextPattern     = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization|cookie|set-cookie|x-api-key|x-goog-api-key|api[_-]?key|apikey|secret[_-]?key|secretaccesskey|sessiontoken|access[_-]?token|refresh[_-]?token|password|passwd|token|signature)\s*[:=]\s*("[^"]*"|'[^']*'|[^\s,;}&]+)`)
	bearerPattern         = regexp.MustCompile(`(?i)\bBearer\s+[^\s,;"'}]+`)
	urlUserInfoPattern    = regexp.MustCompile(`(?i)(https?://)([^/\s@]+)@`)
	signedQueryPattern    = regexp.MustCompile(`(?i)([?&](?:x-amz-[a-z-]+|x-goog-[a-z-]+|signature|sig|credential|access[_-]?token|token|api[_-]?key|apikey|key|secret)=)[^&\s"'<>]+`)
)

// summarizeAPICallRequestBody 生成可写日志的请求体摘要（JSON 脱敏；其它类型只记字节数）。
func summarizeAPICallRequestBody(body any) string {
	if body == nil {
		return ""
	}
	switch typed := body.(type) {
	case string:
		return summarizeAPICallRequestText(typed)
	case []byte:
		return fmt.Sprintf("[binary body len=%d]", len(typed))
	default:
		return truncateLogText(formatAPICallLogPayload(string(encodeAPICallLogJSON(typed))), apiLogRequestTextLimit)
	}
}

// summarizeAPICallRequestText 脱敏并压缩原始请求文本（JSON 或表单/二进制摘要）。
func summarizeAPICallRequestText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") {
		return truncateLogText(formatAPICallLogPayload(raw), apiLogRequestTextLimit)
	}
	return truncateLogText(redactLargePlainLogText(raw), apiLogRequestTextLimit)
}

func summarizeAPICallResponseBody(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if len(body) > apiLogResponseBodyLimit {
		body = body[:apiLogResponseBodyLimit]
	}
	return truncateLogText(string(body), apiLogResponseBodyLimit)
}

func encodeAPICallLogJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return []byte(fmt.Sprintf("%v", value))
	}
	return encoded
}

func apiCallRequestKindFromMethod(method string) string {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "GET", "HEAD":
		return model.ApiCallRequestKindPoll
	case "DELETE":
		return model.ApiCallRequestKindCancel
	default:
		return model.ApiCallRequestKindCreate
	}
}

func formatStoredAPICallBody(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") {
		return truncateLogText(formatAPICallLogPayload(raw), apiLogRequestTextLimit)
	}
	return truncateLogText(redactLargePlainLogText(raw), apiLogRequestTextLimit)
}

func normalizeAPICallResponseLog(responseBody string, errorMessage string, failed bool) string {
	responseBody = strings.TrimSpace(responseBody)
	if responseBody == "" {
		return ""
	}
	formatted := formatAPICallLogPayload(responseBody)
	if !failed && strings.TrimSpace(errorMessage) == "" && !responseIndicatesFailure(responseBody) {
		return formatted
	}
	reason := extractAPICallFailureReason(errorMessage, nil)
	if reason == "" {
		failure := failed || responseIndicatesFailure(responseBody)
		reason = extractAPICallFailureReason(responseBody, &failure)
	}
	if reason == "" {
		return formatted
	}
	if strings.HasPrefix(formatted, "失败原因:") {
		return formatted
	}
	return "失败原因: " + reason + "\n\n原始返回:\n" + formatted
}

func normalizeAPICallErrorLog(errorMessage string, responseBody string, failed *bool) string {
	if strings.TrimSpace(errorMessage) != "" {
		if reason := extractAPICallFailureReason(errorMessage, nil); reason != "" {
			return reason
		}
	}
	if failed == nil {
		responseFailure := false
		failed = &responseFailure
	}
	if reason := extractAPICallFailureReason(responseBody, failed); reason != "" {
		return reason
	}
	return cleanPlainLogText(errorMessage)
}

func responseIndicatesFailure(responseBody string) bool {
	raw := strings.TrimSpace(responseBody)
	if raw == "" {
		return false
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return false
	}
	if errValue, ok := payload["error"]; ok && errValue != nil {
		switch typed := errValue.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return true
			}
		case map[string]any:
			if len(typed) > 0 {
				return true
			}
		default:
			return true
		}
	}
	for _, key := range []string{"status", "state", "task_status"} {
		if status := strings.ToLower(stringField(payload, key)); isTerminalFailureStatus(status) {
			return true
		}
	}
	return false
}

func formatAPICallLogPayload(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var payload any
	if err := json.Unmarshal([]byte(raw), &payload); err == nil {
		redactLargeLogStrings(&payload)
		if encoded, err := json.MarshalIndent(payload, "", "  "); err == nil {
			return string(encoded)
		}
	}
	if strings.Contains(raw, "\ndata:") || strings.HasPrefix(raw, "data:") || strings.Contains(raw, "\nevent:") || strings.HasPrefix(raw, "event:") {
		return formatEventStreamLog(raw)
	}
	return redactLargePlainLogText(raw)
}

func formatEventStreamLog(raw string) string {
	lines := strings.Split(raw, "\n")
	formatted := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			formatted = append(formatted, redactLargePlainLogText(line))
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		if data == "" || data == "[DONE]" {
			formatted = append(formatted, line)
			continue
		}
		var payload any
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			formatted = append(formatted, redactLargePlainLogText(line))
			continue
		}
		redactLargeLogStrings(&payload)
		encoded, err := json.Marshal(payload)
		if err != nil {
			formatted = append(formatted, redactLargePlainLogText(line))
			continue
		}
		formatted = append(formatted, "data: "+string(encoded))
	}
	return strings.TrimSpace(strings.Join(formatted, "\n"))
}

func extractAPICallFailureReason(raw string, failed *bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var payload any
	if err := json.Unmarshal([]byte(raw), &payload); err == nil {
		reasons := []string{}
		gatedFailure := failed != nil && *failed
		collectAPICallFailureReasons(payload, &reasons, failed, gatedFailure)
		if len(reasons) == 0 && !gatedFailure {
			return ""
		}
		return strings.Join(dedupeStrings(reasons), "；")
	}
	cleaned := cleanPlainLogText(raw)
	if destroyed := cleaned == "" || looksLikeSuccessfulLogText(cleaned); destroyed {
		return ""
	}
	if failed == nil || !*failed {
		return ""
	}
	return cleaned
}

func collectAPICallFailureReasons(value any, reasons *[]string, failed *bool, gatedFailure bool) {
	switch typed := value.(type) {
	case map[string]any:
		if gatedFailure {
			if message := stringField(typed, "message"); message != "" {
				*reasons = append(*reasons, message)
			}
			if message := stringField(typed, "msg"); message != "" {
				*reasons = append(*reasons, message)
			}
			if detail := stringField(typed, "detail"); detail != "" {
				*reasons = append(*reasons, detail)
			}
			if reason := stringField(typed, "reason"); reason != "" {
				*reasons = append(*reasons, reason)
			}
		}
		if errValue, ok := typed["error"]; ok && errValue != nil {
			before := len(*reasons)
			if message, ok := errValue.(string); ok && strings.TrimSpace(message) != "" {
				*reasons = append(*reasons, strings.TrimSpace(message))
			} else {
				collectAPICallFailureReasons(errValue, reasons, failed, true)
			}
			if failed != nil && len(*reasons) > before {
				*failed = true
			}
		}
		status := strings.ToLower(stringField(typed, "status"))
		typeName := stringField(typed, "type")
		if status == "failed" || status == "incomplete" || status == "cancelled" || status == "canceled" {
			if failed != nil {
				*failed = true
			}
			if typeName == "image_generation_call" {
				*reasons = append(*reasons, "Responses 图像生成调用失败：image_generation_call 状态为 "+status+"，接口未返回具体错误原因")
			} else if typeName != "" {
				*reasons = append(*reasons, typeName+" 状态为 "+status)
			} else {
				*reasons = append(*reasons, "状态为 "+status)
			}
		}
		for key, item := range typed {
			if key == "instructions" || key == "prompt" || key == "requestBody" || key == "responseBody" {
				continue
			}
			if _, ok := item.(string); ok {
				continue
			}
			collectAPICallFailureReasons(item, reasons, failed, gatedFailure)
		}
	case []any:
		for _, item := range typed {
			collectAPICallFailureReasons(item, reasons, failed, gatedFailure)
		}
	}
}

func stringField(values map[string]any, key string) string {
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
	return truncateLogText(value, apiLogErrorTextLimit)
}

func redactLargePlainLogText(value string) string {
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

func redactLogURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	return redactSecretsInPlainText(raw)
}

func redactLogText(raw string) string {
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
				if isLargeLogString(text) {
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
				if isLargeLogString(text) {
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

func isLargeLogString(value string) bool {
	if strings.HasPrefix(value, "data:image/") {
		return true
	}
	return len(value) > 4096 && looksLikeLogBase64(value)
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

func truncateLogText(value string, limit int) string {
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
