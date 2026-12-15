package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

func GetAICallLogByBillingOrderID(billingOrderID string) (*model.AICallLog, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.AICallLog
	err = db.Where("billing_order_id = ?", billingOrderID).Order("created_at desc").First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func videoSecondsForTaskID(taskID string) (int64, error) {
	task, err := GetTask(taskID)
	if err != nil {
		return 0, err
	}
	if task == nil {
		return 0, errors.New("缺少视频秒数")
	}
	seconds := secondsFromTaskInput(task.InputJSON)
	if seconds <= 0 {
		return 0, errors.New("缺少视频秒数")
	}
	return seconds, nil
}

func secondsFromTaskInput(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload == nil {
		return 0
	}
	if exec, ok := payload["_exec"].(map[string]any); ok {
		if seconds := positiveInt64(exec["videoSeconds"]); seconds > 0 {
			return seconds
		}
	}
	if config, ok := payload["config"].(map[string]any); ok {
		if seconds := positiveInt64(config["videoSeconds"]); seconds > 0 {
			return seconds
		}
	}
	if seconds := positiveInt64(payload["videoSeconds"]); seconds > 0 {
		return seconds
	}
	return 0
}

func positiveInt64(value any) int64 {
	switch typed := value.(type) {
	case string:
		var seconds int64
		if _, err := fmt.Sscan(strings.TrimSpace(typed), &seconds); err != nil || seconds <= 0 {
			return 0
		}
		return seconds
	case float64:
		if typed <= 0 {
			return 0
		}
		return int64(typed)
	case int:
		if typed <= 0 {
			return 0
		}
		return int64(typed)
	case int64:
		if typed <= 0 {
			return 0
		}
		return typed
	default:
		return 0
	}
}

func UpdateBillingOrderTaskID(orderID, taskID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.BillingOrder{}).Where("id = ?", orderID).Updates(map[string]any{
		"task_id":    taskID,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}
