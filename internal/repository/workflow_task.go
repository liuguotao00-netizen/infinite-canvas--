package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func InsertWorkflowTask(task any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(task).Error
}

// CompleteWorkflowTask 将工作流任务写入统一 tasks 终态（影策硬切后不再写 Canvas*/video_tasks）。
func CompleteWorkflowTask(taskID, status string, urls []string, failure string) (bool, string, string, string, error) {
	db, err := DB()
	if err != nil {
		return false, "", "", "", err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return false, "", "", "", errors.New("工作流任务 ID 无效")
	}
	changed := false
	billingOrderID := ""
	channelID := ""
	userID := ""
	err = db.Transaction(func(tx *gorm.DB) error {
		var task model.Task
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "id = ?", taskID).Error; err != nil {
			return err
		}
		switch task.Status {
		case model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled:
			return nil
		}
		now := time.Now()
		updates := map[string]any{
			"updated_at":   now,
			"completed_at": now,
			"progress":     100,
			"lease_owner":  "",
			"lease_expires_at": nil,
			"next_poll_at": nil,
		}
		normalized := strings.TrimSpace(status)
		if normalized == "completed" || normalized == "succeeded" {
			updates["status"] = model.TaskStatusSucceeded
			updates["stage"] = "完成"
			updates["error"] = ""
			result := map[string]any{}
			_ = json.Unmarshal([]byte(strings.TrimSpace(task.ResultJSON)), &result)
			if result == nil {
				result = map[string]any{}
			}
			if len(urls) > 0 {
				result["url"] = urls[0]
				switch {
				case strings.HasPrefix(taskID, "wf-image-") || task.Type == "canvas_image":
					result["image_url"] = urls[0]
					result["image_urls"] = urls
				case strings.HasPrefix(taskID, "wf-video-") || task.Type == "canvas_video" || task.Type == "video":
					result["video_url"] = urls[0]
					result["data"] = []map[string]any{{"url": urls[0]}}
				case strings.HasPrefix(taskID, "wf-audio-") || task.Type == "canvas_audio":
					result["audio_url"] = urls[0]
				}
				result["urls"] = urls
			}
			raw, _ := json.Marshal(result)
			updates["result_json"] = string(raw)
		} else {
			updates["status"] = model.TaskStatusFailed
			updates["stage"] = "失败"
			updates["error"] = firstNonEmptyRepo(strings.TrimSpace(failure), "工作流任务失败")
		}
		update := tx.Model(&model.Task{}).
			Where("id = ? AND status IN ?", task.ID, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).
			Updates(updates)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected == 0 {
			return nil
		}
		billingOrderID = task.BillingOrderID
		userID = task.UserID
		channelID = workflowChannelIDFromInput(task.InputJSON)
		changed = true
		return nil
	})
	return changed, billingOrderID, channelID, userID, err
}

func workflowChannelIDFromInput(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return ""
	}
	if exec, _ := payload["_exec"].(map[string]any); exec != nil {
		if id, _ := exec["channelId"].(string); strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
		if id, _ := exec["userChannelId"].(string); strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	if cfg, _ := payload["config"].(map[string]any); cfg != nil {
		if id, _ := cfg["channelId"].(string); strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	return ""
}
