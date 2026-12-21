package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	channelsservice "mfncanvas/internal/modules/channels/service"

	"encoding/json"

	"strconv"
	"strings"
)

// CreateTaskRequest 选模只在 input.config（channelId+model）。
type CreateTaskRequest struct {
	LogicalModelID string         `json:"logicalModelId,omitempty"`
	Type           string         `json:"type"`
	Operation      string         `json:"operation,omitempty"`
	Prompt         string         `json:"prompt"`
	Input          map[string]any `json:"input"`
	Source         string         `json:"source,omitempty"`
	SourceID       string         `json:"sourceId,omitempty"`
	NodeID         string         `json:"nodeId,omitempty"`
	ClientTaskID   string         `json:"clientTaskId,omitempty"`
	IdempotencyKey string         `json:"idempotencyKey,omitempty"`
}

type CreateTaskResult struct {
	Type string      `json:"type"`
	Task TaskSummary `json:"task"`
}

func CreateTaskMode(taskType string) (string, error) {
	switch strings.TrimSpace(taskType) {
	case "canvas_image":
		return "image", nil
	case "canvas_video", "video":
		return "video", nil
	case "canvas_audio":
		return "audio", nil
	case "canvas_text":
		return "text", nil
	default:
		return "", settingssvc.BadRequest("不支持的任务类型")
	}
}

func WorkflowInputString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(channelsservice.StringifyCatalogValue(value))
}

func WorkflowInputBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		text := strings.ToLower(strings.TrimSpace(typed))
		return text == "true" || text == "1"
	case float64:
		return typed != 0
	default:
		return false
	}
}

func WorkflowInputInt(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		n, _ := typed.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(typed))
		return n
	default:
		return 0
	}
}

func WorkflowInputFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case json.Number:
		n, _ := typed.Float64()
		return n
	case string:
		n, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return n
	default:
		return 0
	}
}

func WorkflowMediaList(value any) []string {
	switch typed := value.(type) {
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if strings.TrimSpace(item) != "" {
				out = append(out, strings.TrimSpace(item))
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			switch current := item.(type) {
			case string:
				if strings.TrimSpace(current) != "" {
					out = append(out, strings.TrimSpace(current))
				}
			case map[string]any:
				for _, key := range []string{"dataUrl", "url", "dataURL"} {
					if text := WorkflowInputString(current[key]); text != "" {
						out = append(out, text)
						break
					}
				}
			}
		}
		return out
	default:
		return nil
	}
}
