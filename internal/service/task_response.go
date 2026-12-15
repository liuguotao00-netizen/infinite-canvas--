package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/model"
)

// UnifiedTaskPublicResponse 把统一 Task 投影成公开任务 JSON（id、providerRequestId、字符串 error 等）。
func UnifiedTaskPublicResponse(task *model.Task) map[string]any {
	if task == nil {
		return map[string]any{}
	}
	status := publicTaskStatus(task.Status)
	result := map[string]any{
		"id":          task.ID,
		"type":        task.Type,
		"model":       task.Model,
		"status":      status,
		"progress":    task.Progress,
		"prompt":      task.Prompt,
		"createdAt":   task.CreatedAt,
		"updatedAt":   task.UpdatedAt,
		"startedAt":   task.StartedAt,
		"completedAt": task.CompletedAt,
	}
	exec := parseTaskExecEnvelope(task.InputJSON)
	if exec.Source != "" {
		result["source"] = exec.Source
		result["sourceId"] = exec.SourceID
	}
	if exec.NodeID != "" {
		result["nodeId"] = exec.NodeID
	}
	if task.ProviderRequestID != "" {
		result["providerRequestId"] = task.ProviderRequestID
	}
	switch strings.TrimSpace(task.Type) {
	case "canvas_image":
		result["object"] = "canvas.image.task"
		result["generationType"] = "generations"
	case "canvas_audio":
		result["object"] = "canvas.audio.task"
	case "canvas_text":
		result["object"] = "canvas.text.task"
	case "canvas_video", "video":
		result["object"] = "video"
		if exec.ChannelID != "" {
			result["channelId"] = exec.ChannelID
		}
		if exec.UserChannelID != "" {
			result["userChannelId"] = exec.UserChannelID
		}
		if exec.ChannelName != "" {
			result["channelName"] = exec.ChannelName
		}
		if exec.VideoSeconds != "" {
			result["videoSeconds"] = exec.VideoSeconds
		}
		if exec.Size != "" {
			result["size"] = exec.Size
		}
	}
	mergeTaskResultFields(result, task.ResultJSON)
	if task.TextDraft != "" {
		if _, ok := result["text"]; !ok {
			result["text"] = task.TextDraft
		}
	}
	if strings.TrimSpace(task.Error) != "" {
		result["error"] = task.Error
	}
	if task.Status == model.TaskStatusFailed && strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		result["canRecoverMedia"] = true
	}
	return result
}

func publicTaskStatus(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSucceeded:
		return "completed"
	case model.TaskStatusCancelled:
		return "cancelled"
	case model.TaskStatusFailed:
		return "failed"
	case model.TaskStatusQueued:
		return "queued"
	case model.TaskStatusRunning:
		return "running"
	default:
		s := strings.TrimSpace(string(status))
		if s == "" {
			return "queued"
		}
		return s
	}
}

func mergeTaskResultFields(dst map[string]any, resultJSON string) {
	resultJSON = strings.TrimSpace(resultJSON)
	if resultJSON == "" {
		return
	}
	var payload map[string]any
	if json.Unmarshal([]byte(resultJSON), &payload) != nil || payload == nil {
		return
	}
	for key, value := range payload {
		if value == nil || taskResultFieldBlocked(key) {
			continue
		}
		dst[key] = value
	}
	if url, _ := payload["url"].(string); strings.TrimSpace(url) != "" {
		dst["url"] = url
	}
}

// taskResultFieldBlocked 拒绝把协议/上游中间键合并进对外统一任务 JSON。
func taskResultFieldBlocked(key string) bool {
	switch key {
	case "upstreamTaskId", "taskId", "task_id", "requestId", "request_id",
		"response", "image_url", "video_url", "audio_url", "data":
		return true
	default:
		return false
	}
}
