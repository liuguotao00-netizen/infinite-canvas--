package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/model"
)

// UnifiedTaskPublicResponse 把统一 Task 投影成前端既有 CreateTaskResult.task 形状。
func UnifiedTaskPublicResponse(task *model.Task) map[string]any {
	if task == nil {
		return map[string]any{}
	}
	status := publicTaskStatus(task.Status)
	result := map[string]any{
		"id":           task.ID,
		"type":         task.Type,
		"model":        task.Model,
		"status":       status,
		"progress":     task.Progress,
		"prompt":       task.Prompt,
		"created_at":   task.CreatedAt,
		"updated_at":   task.UpdatedAt,
		"createdAt":    task.CreatedAt,
		"updatedAt":    task.UpdatedAt,
		"started_at":   task.StartedAt,
		"startedAt":    task.StartedAt,
		"completed_at": task.CompletedAt,
		"completedAt":  task.CompletedAt,
	}
	exec := parseTaskExecEnvelope(task.InputJSON)
	if exec.Source != "" {
		result["source"] = exec.Source
		result["source_id"] = exec.SourceID
		result["sourceId"] = exec.SourceID
	}
	if exec.NodeID != "" {
		result["node_id"] = exec.NodeID
		result["nodeId"] = exec.NodeID
	}
	if task.ProviderRequestID != "" {
		result["upstreamTaskId"] = task.ProviderRequestID
		result["task_id"] = task.ProviderRequestID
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
		if exec.Seconds != "" {
			result["seconds"] = exec.Seconds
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
		result["error"] = map[string]any{"message": task.Error}
		result["error_detail"] = task.Error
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
		if value == nil {
			continue
		}
		dst[key] = value
	}
	if url, _ := payload["url"].(string); strings.TrimSpace(url) != "" {
		dst["url"] = url
		object, _ := dst["object"].(string)
		object = strings.ToLower(strings.TrimSpace(object))
		if _, ok := dst["image_url"]; !ok && strings.Contains(object, "image") {
			dst["image_url"] = url
		}
		if _, ok := dst["audio_url"]; !ok && strings.Contains(object, "audio") {
			dst["audio_url"] = url
		}
		if _, ok := dst["video_url"]; !ok && object == "video" {
			dst["video_url"] = url
			dst["data"] = []map[string]any{{"url": url}}
		}
	}
}
