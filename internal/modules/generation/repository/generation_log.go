package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	"strings"

	"gorm.io/gorm"
)

// visibleGenerationLogQuery 排除隐藏任务与内部草稿对应的作品历史，无 task_id 的历史记录仍返回。
func visibleGenerationLogQuery(db *gorm.DB, userID, table string) *gorm.DB {
	return db.Where("user_id = ? AND deleted_at = ?", userID, "").
		Where("(task_id = '' OR task_id IS NULL OR NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = "+table+".task_id AND (t.user_hidden_at IS NOT NULL OR t.execution_kind = ?)))", generationdto.ExecutionKindAgentDraft)
}

func (store *Store) ListVideoGenerationLogs(userID string, limit int) ([]generationdto.VideoGenerationLog, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 500
	}
	var logs []generationdto.VideoGenerationLog
	err = visibleGenerationLogQuery(db, userID, "video_generation_logs").Order("created_at DESC").Limit(limit).Find(&logs).Error
	return logs, err
}

func (store *Store) UpsertVideoGenerationLogs(userID string, logs []generationdto.VideoGenerationLog) error {
	db := store.DB()
	for _, log := range logs {
		log.UserID = userID
		if strings.TrimSpace(log.ID) == "" || store.isDeletedVideoGenerationLog(userID, log) {
			continue
		}
		var existing generationdto.VideoGenerationLog
		found := false
		if err := db.Where("user_id = ? AND id = ?", userID, log.ID).First(&existing).Error; err == nil {
			found = true
		} else if log.TaskID != "" {
			if err := db.Where("user_id = ? AND deleted_at = ? AND task_id = ?", userID, "", log.TaskID).First(&existing).Error; err == nil {
				found = true
			}
		}
		if !found && log.VideoID != "" {
			if err := db.Where("user_id = ? AND deleted_at = ? AND video_id = ?", userID, "", log.VideoID).First(&existing).Error; err == nil {
				found = true
			}
		}
		if found {
			log.ID = existing.ID
			log.UserID = userID
			log.DeletedAt = ""
		}
		if err := db.Save(&log).Error; err != nil {
			return err
		}
		if err := recomputeGenerationLogStorageBytes(db, "video_generation_logs", log.ID); err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) SoftDeleteVideoGenerationLog(userID string, id string, deletedAt string) error {
	db := store.DB()
	var err error
	var log generationdto.VideoGenerationLog
	err = db.Where("user_id = ? AND (id = ? OR task_id = ? OR video_id = ?)", userID, id, id, id).First(&log).Error
	if err != nil {
		return nil
	}
	return db.Model(&log).Updates(map[string]any{
		"deleted_at":    deletedAt,
		"updated_at":    deletedAt,
		"payload_json":  "",
		"storage_bytes": 0,
	}).Error
}

func (store *Store) SoftDeleteVideoGenerationLogs(userID string, ids []string, deletedAt string) error {
	db := store.DB()
	keys := generationLogIdentityValues(ids...)
	if len(keys) == 0 {
		return nil
	}
	return db.Model(&generationdto.VideoGenerationLog{}).
		Where("user_id = ? AND (id IN ? OR task_id IN ? OR video_id IN ?)", userID, keys, keys, keys).
		Updates(map[string]any{
			"deleted_at":    deletedAt,
			"updated_at":    deletedAt,
			"payload_json":  "",
			"storage_bytes": 0,
		}).Error
}

func (store *Store) CleanupDeletedVideoGenerationLogs(before string) error {
	db := store.DB()
	return db.Where("deleted_at <> ? AND deleted_at < ?", "", before).Delete(&generationdto.VideoGenerationLog{}).Error
}

func (store *Store) ListImageGenerationLogs(userID string, limit int) ([]generationdto.ImageGenerationLog, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 500
	}
	var logs []generationdto.ImageGenerationLog
	err = visibleGenerationLogQuery(db, userID, "image_generation_logs").Order("created_at DESC").Limit(limit).Find(&logs).Error
	return logs, err
}

func (store *Store) UpsertImageGenerationLogs(userID string, logs []generationdto.ImageGenerationLog) error {
	db := store.DB()
	for _, log := range logs {
		log.UserID = userID
		if strings.TrimSpace(log.ID) == "" || store.isDeletedImageGenerationLog(userID, log) {
			continue
		}
		var existing generationdto.ImageGenerationLog
		found := false
		if err := db.Where("user_id = ? AND id = ?", userID, log.ID).First(&existing).Error; err == nil {
			found = true
		} else if log.TaskID != "" {
			if err := db.Where("user_id = ? AND deleted_at = ? AND task_id = ?", userID, "", log.TaskID).First(&existing).Error; err == nil {
				found = true
			}
		}
		if !found && log.ImageID != "" {
			if err := db.Where("user_id = ? AND deleted_at = ? AND image_id = ?", userID, "", log.ImageID).First(&existing).Error; err == nil {
				found = true
			}
		}
		if found {
			log.ID = existing.ID
			log.UserID = userID
			log.DeletedAt = ""
		}
		if err := db.Save(&log).Error; err != nil {
			return err
		}
		if err := recomputeGenerationLogStorageBytes(db, "image_generation_logs", log.ID); err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) SoftDeleteImageGenerationLog(userID string, id string, deletedAt string) error {
	db := store.DB()
	var err error
	var log generationdto.ImageGenerationLog
	err = db.Where("user_id = ? AND (id = ? OR task_id = ? OR image_id = ?)", userID, id, id, id).First(&log).Error
	if err != nil {
		return nil
	}
	return db.Model(&log).Updates(map[string]any{
		"deleted_at":    deletedAt,
		"updated_at":    deletedAt,
		"payload_json":  "",
		"storage_bytes": 0,
	}).Error
}

func (store *Store) SoftDeleteImageGenerationLogs(userID string, ids []string, deletedAt string) error {
	db := store.DB()
	keys := generationLogIdentityValues(ids...)
	if len(keys) == 0 {
		return nil
	}
	return db.Model(&generationdto.ImageGenerationLog{}).
		Where("user_id = ? AND (id IN ? OR task_id IN ? OR image_id IN ?)", userID, keys, keys, keys).
		Updates(map[string]any{
			"deleted_at":    deletedAt,
			"updated_at":    deletedAt,
			"payload_json":  "",
			"storage_bytes": 0,
		}).Error
}

func (store *Store) CleanupDeletedImageGenerationLogs(before string) error {
	db := store.DB()
	return db.Where("deleted_at <> ? AND deleted_at < ?", "", before).Delete(&generationdto.ImageGenerationLog{}).Error
}

func (store *Store) isDeletedVideoGenerationLog(userID string, log generationdto.VideoGenerationLog) bool {
	db := store.DB()
	keys := generationLogIdentityValues(log.ID, log.TaskID, log.VideoID)
	if len(keys) == 0 {
		return false
	}
	var count int64
	_ = db.Model(&generationdto.VideoGenerationLog{}).
		Where("user_id = ? AND deleted_at <> ? AND (id IN ? OR task_id IN ? OR video_id IN ?)", userID, "", keys, keys, keys).
		Count(&count).Error
	return count > 0
}

func (store *Store) isDeletedImageGenerationLog(userID string, log generationdto.ImageGenerationLog) bool {
	db := store.DB()
	keys := generationLogIdentityValues(log.ID, log.TaskID, log.ImageID)
	if len(keys) == 0 {
		return false
	}
	var count int64
	_ = db.Model(&generationdto.ImageGenerationLog{}).
		Where("user_id = ? AND deleted_at <> ? AND (id IN ? OR task_id IN ? OR image_id IN ?)", userID, "", keys, keys, keys).
		Count(&count).Error
	return count > 0
}

func generationLogIdentityValues(values ...string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			result = append(result, value)
			seen[value] = true
		}
	}
	return result
}
