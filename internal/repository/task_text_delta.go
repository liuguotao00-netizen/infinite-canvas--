package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/model"
)

const taskTextDeltaRetention = 7 * 24 * time.Hour

func AppendTaskTextDelta(userID, taskID, content string) (model.TaskTextDelta, error) {
	userID = strings.TrimSpace(userID)
	taskID = strings.TrimSpace(taskID)
	if userID == "" || taskID == "" || content == "" {
		return model.TaskTextDelta{}, errors.New("文本增量缺少用户、任务或内容")
	}
	db, err := DB()
	if err != nil {
		return model.TaskTextDelta{}, err
	}
	var created model.TaskTextDelta
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		lastErr = db.Transaction(func(tx *gorm.DB) error {
			var usage struct {
				Max int64
			}
			if err := tx.Model(&model.TaskTextDelta{}).
				Select("COALESCE(MAX(sequence), 0) AS max").
				Where("task_id = ?", taskID).
				Scan(&usage).Error; err != nil {
				return err
			}
			now := time.Now()
			created = model.TaskTextDelta{
				ID:        uuid.NewString(),
				UserID:    userID,
				TaskID:    taskID,
				Sequence:  usage.Max + 1,
				Content:   content,
				ByteCount: int64(len([]byte(content))),
				CreatedAt: now,
				ExpiresAt: now.Add(taskTextDeltaRetention),
			}
			return tx.Create(&created).Error
		})
		if lastErr == nil {
			return created, nil
		}
		if !isTaskTextDeltaConflict(lastErr) {
			return model.TaskTextDelta{}, lastErr
		}
	}
	return model.TaskTextDelta{}, lastErr
}

func ListTaskTextDeltas(userID, taskID string, after int64, limit int) ([]model.TaskTextDelta, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	var items []model.TaskTextDelta
	err = db.Where("user_id = ? AND task_id = ? AND sequence > ?", strings.TrimSpace(userID), strings.TrimSpace(taskID), after).
		Order("sequence asc").
		Limit(limit).
		Find(&items).Error
	return items, err
}

func isTaskTextDeltaConflict(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique") || strings.Contains(text, "duplicate")
}
