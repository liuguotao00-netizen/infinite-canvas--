package repository

import (
	"errors"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const taskTextDeltaRetention = 7 * 24 * time.Hour

func (store *Store) AppendTaskTextDelta(userID, taskID, kind, content string) (generationdto.TaskTextDelta, error) {
	userID = strings.TrimSpace(userID)
	taskID = strings.TrimSpace(taskID)
	kind = strings.TrimSpace(kind)
	if kind != "reasoning" {
		kind = "text"
	}
	if userID == "" || taskID == "" || content == "" {
		return generationdto.TaskTextDelta{}, errors.New("文本增量缺少用户、任务或内容")
	}
	db := store.DB()
	var created generationmodel.TaskTextDelta
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		lastErr = db.Transaction(func(tx *gorm.DB) error {
			var usage struct {
				Max int64
			}
			if err := tx.Model(&generationmodel.TaskTextDelta{}).
				Select("COALESCE(MAX(sequence), 0) AS max").
				Where("task_id = ?", taskID).
				Scan(&usage).Error; err != nil {
				return err
			}
			now := time.Now()
			created = generationmodel.TaskTextDelta{
				ID:        uuid.NewString(),
				UserID:    userID,
				TaskID:    taskID,
				Sequence:  usage.Max + 1,
				Kind:      kind,
				Content:   content,
				ByteCount: int64(len([]byte(content))),
				CreatedAt: now,
				ExpiresAt: now.Add(taskTextDeltaRetention),
			}
			return tx.Create(&created).Error
		})
		if lastErr == nil {
			return generationdto.TaskTextDelta(created), nil
		}
		if !isTaskTextDeltaConflict(lastErr) {
			return generationdto.TaskTextDelta{}, lastErr
		}
	}
	return generationdto.TaskTextDelta{}, lastErr
}

func (store *Store) ListTaskTextDeltas(userID, taskID string, after int64, limit int) ([]generationdto.TaskTextDelta, error) {
	db := store.DB()
	var err error
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	var items []generationmodel.TaskTextDelta
	err = db.Where("user_id = ? AND task_id = ? AND sequence > ?", strings.TrimSpace(userID), strings.TrimSpace(taskID), after).
		Order("sequence asc").
		Limit(limit).
		Find(&items).Error
	return taskTextDeltasToDTO(items), err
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
