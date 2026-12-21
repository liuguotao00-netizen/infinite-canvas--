package service

import (
	"encoding/json"
	"strconv"
	"strings"
)

// TaskSummary 是统一任务的公开读模型。媒体只在 resultJson / outputs，不把结果键摊到根上。
func TaskOutputMediaType(taskType string) string {
	switch {
	case strings.Contains(taskType, "video"):
		return "video"
	case strings.Contains(taskType, "audio"):
		return "audio"
	case strings.Contains(taskType, "image"):
		return "image"
	default:
		return ""
	}
}

func PublicResultMap(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var payload any
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return nil
	}
	cleaned, _ := sanitizePublicResultValue(payload).(map[string]any)
	if len(cleaned) == 0 {
		return nil
	}
	for _, key := range []string{"url", "urls", "image_urls", "image_url", "video_url", "audio_url"} {
		delete(cleaned, key)
	}
	return cleaned
}

func MarshalPublicResult(result map[string]any) string {
	if len(result) == 0 {
		return ""
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return ""
	}
	return string(raw)
}

func sanitizePublicResultValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		cleaned := make(map[string]any, len(item))
		for key, child := range item {
			if child == nil || publicResultKeyBlocked(key) {
				continue
			}
			cleaned[key] = sanitizePublicResultValue(child)
		}
		return cleaned
	case []any:
		cleaned := make([]any, len(item))
		for i, child := range item {
			cleaned[i] = sanitizePublicResultValue(child)
		}
		return cleaned
	default:
		return value
	}
}

func publicResultKeyBlocked(key string) bool {
	switch key {
	case "task_id", "taskId", "video_id", "videoId", "upstreamTaskId", "requestId", "request_id", "response":
		return true
	default:
		return false
	}
}

func TaskResultString(item map[string]any, key string) string {
	if item == nil {
		return ""
	}
	value, _ := item[key].(string)
	return strings.TrimSpace(value)
}

func TaskStringList(value any) []string {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			text, _ := item.(string)
			text = strings.TrimSpace(text)
			if text != "" {
				out = append(out, text)
			}
		}
		return out
	case []string:
		out := make([]string, 0, len(items))
		for _, item := range items {
			item = strings.TrimSpace(item)
			if item != "" {
				out = append(out, item)
			}
		}
		return out
	default:
		return nil
	}
}

func UniqueTaskStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func TaskJSONInt(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		parsed := int(number)
		return parsed, float64(parsed) == number
	case int:
		return number, true
	case int64:
		parsed := int(number)
		return parsed, int64(parsed) == number
	case json.Number:
		parsed, err := strconv.Atoi(number.String())
		return parsed, err == nil
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(number))
		return parsed, err == nil
	default:
		return 0, false
	}
}
