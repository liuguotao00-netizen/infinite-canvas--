package service

import (
	logsdto "mfncanvas/internal/modules/logs/dto"

	"net/http"
	"strings"
)

// EnrichAPICallLog 影策硬切：从响应体（JSON 或 SSE）补全用量与上游 ID，再估算费用。
func EnrichAPICallLog(log *logsdto.ApiCallLog, responseBody []byte) (bool, error) {
	if log == nil {
		return false, nil
	}
	capability := strings.TrimSpace(log.Capability)
	usage := ParseTokenUsageFromResponse(responseBody, capability)
	if usage.Available {
		log.InputTokens = usage.InputTokens
		log.OutputTokens = usage.OutputTokens
		log.CachedTokens = usage.CachedTokens
		log.CacheWriteTokens = usage.CacheWriteTokens
		log.UsageAvailable = true
	}
	if log.ProviderRequestID == "" {
		for _, payload := range ProviderResponsePayloads(responseBody) {
			if id := firstPayloadString(payload, "id", "task_id", "taskId", "request_id"); id != "" {
				log.ProviderRequestID = id
				break
			}
		}
	}
	if log.ProviderStatus == "" {
		for _, payload := range ProviderResponsePayloads(responseBody) {
			if status := firstPayloadString(payload, "status", "task_status", "state"); status != "" {
				log.ProviderStatus = string([]rune(status)[:min(len([]rune(status)), 32)])
				break
			}
		}
	}
	if log.MediaCount <= 0 {
		log.MediaCount = countAPICallResponseMedia(responseBody)
	}

	return usage.Available, nil
}

// providerRequestIsBillable 只把会新建上游生成的 POST 记为可计费。
// 取消、上传和 cache-* 不产生生成费用；其余方法（GET 回查、DELETE 取消）也不计费。
func ProviderRequestIsBillable(method, requestKind string) bool {
	if !strings.EqualFold(strings.TrimSpace(method), http.MethodPost) {
		return false
	}
	kind := strings.ToLower(strings.TrimSpace(requestKind))
	switch {
	case kind == "cancel", kind == "upload", strings.HasPrefix(kind, "cache-"):
		return false
	default:
		return true
	}
}

func countAPICallResponseMedia(responseBody []byte) int {
	count := 0
	for _, payload := range ProviderResponsePayloads(responseBody) {
		for _, key := range []string{"data", "images", "videos", "audios"} {
			if items, ok := payload[key].([]any); ok && len(items) > count {
				count = len(items)
			}
		}
		if output, ok := payload["output"].(map[string]any); ok {
			if items, ok := output["images"].([]any); ok && len(items) > count {
				count = len(items)
			}
			if items, ok := output["videos"].([]any); ok && len(items) > count {
				count = len(items)
			}
		}
	}
	return count
}

func firstPayloadString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := payload[key]; ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}
