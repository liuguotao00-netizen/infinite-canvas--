package application

import (
	"encoding/json"
	"testing"
)

func TestVideoGenerationLogFromPayloadUsesNestedTaskOnly(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{
		"id":      "log-1",
		"status":  "成功",
		"taskId":  "legacy-root-task",
		"videoId": "legacy-root-video",
		"task": map[string]any{
			"id":       "task-nested",
			"video_id": "vid-nested",
		},
		"video": map[string]any{"id": "video-card-1"},
	})
	log := videoGenerationLogFromPayload(raw)
	if log.TaskID != "task-nested" {
		t.Fatalf("TaskID=%q want task-nested", log.TaskID)
	}
	if log.VideoID != "vid-nested" {
		t.Fatalf("VideoID=%q want vid-nested (task.video_id wins over video.id)", log.VideoID)
	}
}

func TestImageGenerationLogFromPayloadUsesNestedTaskOnly(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{
		"id":      "log-2",
		"status":  "成功",
		"taskId":  "legacy-root",
		"imageId": "legacy-image",
		"task":    map[string]any{"id": "task-img"},
		"image":   map[string]any{"id": "image-1", "url": "https://example.com/a.png"},
	})
	log := imageGenerationLogFromPayload(raw)
	if log.TaskID != "task-img" {
		t.Fatalf("TaskID=%q want task-img", log.TaskID)
	}
	if log.ImageID != "image-1" {
		t.Fatalf("ImageID=%q want image-1", log.ImageID)
	}
}
