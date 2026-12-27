package repository

import (
	"context"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	generationLogUpsertBatchSize = 200
	generationLogDeleteBatchSize = 1000
)

// visibleGenerationLogQuery 排除隐藏任务与内部草稿对应的作品历史，无 task_id 的历史记录仍返回。
func visibleGenerationLogQuery(db *gorm.DB, userID, table string) *gorm.DB {
	return db.Where("user_id = ? AND deleted_at = ?", userID, "").
		Where("(task_id = '' OR task_id IS NULL OR NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = "+table+".task_id AND (t.user_hidden_at IS NOT NULL OR t.execution_kind = ?)))", generationdto.ExecutionKindAgentDraft)
}

func (store *Store) ListVideoGenerationLogs(userID string, limit int) ([]generationmodel.VideoGenerationLog, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 500
	}
	var logs []generationmodel.VideoGenerationLog
	err = visibleGenerationLogQuery(db, userID, "video_generation_logs").Order("created_at DESC").Limit(limit).Find(&logs).Error
	return logs, err
}

// UpsertVideoGenerationLogs 批量写入/更新视频作品历史：按批一次性预查已有/已软删键并批量 upsert，消除循环 4N 查询与逐条字节重算。
func (store *Store) UpsertVideoGenerationLogs(userID string, logs []generationmodel.VideoGenerationLog) error {
	if len(logs) == 0 {
		return nil
	}
	db := store.DB()
	for start := 0; start < len(logs); start += generationLogUpsertBatchSize {
		end := start + generationLogUpsertBatchSize
		if end > len(logs) {
			end = len(logs)
		}
		if err := upsertVideoGenerationLogsBatch(db, userID, logs[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func upsertVideoGenerationLogsBatch(db *gorm.DB, userID string, batch []generationmodel.VideoGenerationLog) error {
	keySet := make(map[string]struct{}, len(batch)*3)
	allKeys := make([]string, 0, len(batch)*3)
	addKey := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		if _, dup := keySet[v]; dup {
			return
		}
		keySet[v] = struct{}{}
		allKeys = append(allKeys, v)
	}
	valid := make([]generationmodel.VideoGenerationLog, 0, len(batch))
	for _, item := range batch {
		if strings.TrimSpace(item.ID) == "" {
			continue
		}
		valid = append(valid, item)
		addKey(item.ID)
		addKey(item.TaskID)
		addKey(item.VideoID)
	}
	if len(valid) == 0 {
		return nil
	}
	var existingRows []generationmodel.VideoGenerationLog
	if err := db.Where("user_id = ? AND (id IN ? OR task_id IN ? OR video_id IN ?)", userID, allKeys, allKeys, allKeys).
		Find(&existingRows).Error; err != nil {
		return err
	}
	deletedKeys := make(map[string]struct{}, len(existingRows))
	byID := make(map[string]string, len(existingRows)+len(valid))
	byTaskID := make(map[string]string, len(existingRows)+len(valid))
	byVideoID := make(map[string]string, len(existingRows)+len(valid))
	for _, row := range existingRows {
		if row.DeletedAt != "" {
			for _, k := range generationLogIdentityValues(row.ID, row.TaskID, row.VideoID) {
				deletedKeys[k] = struct{}{}
			}
			continue
		}
		byID[row.ID] = row.ID
		if row.TaskID != "" {
			if _, ok := byTaskID[row.TaskID]; !ok {
				byTaskID[row.TaskID] = row.ID
			}
		}
		if row.VideoID != "" {
			if _, ok := byVideoID[row.VideoID]; !ok {
				byVideoID[row.VideoID] = row.ID
			}
		}
	}
	order := make([]string, 0, len(valid))
	merged := make(map[string]generationmodel.VideoGenerationLog, len(valid))
	for _, item := range valid {
		deleted := false
		for _, k := range generationLogIdentityValues(item.ID, item.TaskID, item.VideoID) {
			if _, ok := deletedKeys[k]; ok {
				deleted = true
				break
			}
		}
		if deleted {
			continue
		}
		if existingID, ok := byID[item.ID]; ok {
			item.ID = existingID
		} else if item.TaskID != "" {
			if existingID, ok := byTaskID[item.TaskID]; ok {
				item.ID = existingID
			} else if item.VideoID != "" {
				if existingID, ok := byVideoID[item.VideoID]; ok {
					item.ID = existingID
				}
			}
		} else if item.VideoID != "" {
			if existingID, ok := byVideoID[item.VideoID]; ok {
				item.ID = existingID
			}
		}
		item.UserID = userID
		item.DeletedAt = ""
		item.StorageBytes = int64(len(item.PayloadJSON))
		byID[item.ID] = item.ID
		if item.TaskID != "" {
			byTaskID[item.TaskID] = item.ID
		}
		if item.VideoID != "" {
			byVideoID[item.VideoID] = item.ID
		}
		if _, exists := merged[item.ID]; !exists {
			order = append(order, item.ID)
		}
		merged[item.ID] = item
	}
	if len(order) == 0 {
		return nil
	}
	toUpsert := make([]generationmodel.VideoGenerationLog, 0, len(order))
	for _, id := range order {
		toUpsert = append(toUpsert, merged[id])
	}
	// 主键冲突仅更新归属同一用户的记录，防止跨用户覆盖，并同事务维护结构化 resource_references。
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"task_id", "video_id", "status", "payload_json", "created_at", "updated_at", "deleted_at", "storage_bytes",
			}),
			Where: clause.Where{Exprs: []clause.Expression{
				clause.Eq{Column: "video_generation_logs.user_id", Value: userID},
			}},
		}).CreateInBatches(&toUpsert, 100).Error; err != nil {
			return err
		}
		byOwner := make(map[string][]string, len(toUpsert))
		for _, item := range toUpsert {
			ids := sharedassets.ExtractResourceIDsFromTexts(item.PayloadJSON)
			ids = append(ids, sharedassets.ExtractResourceIDsFromDirectValues(item.VideoID)...)
			byOwner[item.ID] = ids
		}
		return database.ReplaceBatchResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerVideoLog, userID, byOwner, time.Now().UTC())
	})
}

func (store *Store) SoftDeleteVideoGenerationLog(userID string, id string, deletedAt string) error {
	db := store.DB()
	var log generationmodel.VideoGenerationLog
	if err := db.Where("user_id = ? AND (id = ? OR task_id = ? OR video_id = ?)", userID, id, id, id).First(&log).Error; err != nil {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&log).Updates(map[string]any{
			"deleted_at":    deletedAt,
			"updated_at":    deletedAt,
			"payload_json":  "",
			"storage_bytes": 0,
		}).Error; err != nil {
			return err
		}
		return database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerVideoLog, log.ID)
	})
}

func (store *Store) SoftDeleteVideoGenerationLogs(userID string, ids []string, deletedAt string) error {
	db := store.DB()
	keys := generationLogIdentityValues(ids...)
	if len(keys) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var matchedIDs []string
		if err := tx.Model(&generationmodel.VideoGenerationLog{}).
			Where("user_id = ? AND (id IN ? OR task_id IN ? OR video_id IN ?)", userID, keys, keys, keys).
			Pluck("id", &matchedIDs).Error; err != nil {
			return err
		}
		if len(matchedIDs) == 0 {
			return nil
		}
		if err := tx.Model(&generationmodel.VideoGenerationLog{}).
			Where("user_id = ? AND id IN ?", userID, matchedIDs).
			Updates(map[string]any{
				"deleted_at":    deletedAt,
				"updated_at":    deletedAt,
				"payload_json":  "",
				"storage_bytes": 0,
			}).Error; err != nil {
			return err
		}
		return database.DeleteResourceReferencesByOwnersTx(tx, storagedto.ResourceReferenceOwnerVideoLog, matchedIDs)
	})
}

// CleanupDeletedVideoGenerationLogs 按每批 1000 行循环清理到期软删视频作品历史，避免整表长锁并响应上下文取消。
func (store *Store) CleanupDeletedVideoGenerationLogs(before string) error {
	db := store.DB()
	var ctx context.Context
	if db.Statement != nil {
		ctx = db.Statement.Context
	}
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		var deletedIDs []string
		if err := db.Raw(
			`DELETE FROM video_generation_logs WHERE ctid IN (SELECT ctid FROM video_generation_logs WHERE deleted_at <> ? AND deleted_at < ? LIMIT ?) RETURNING id`,
			"", before, generationLogDeleteBatchSize,
		).Scan(&deletedIDs).Error; err != nil {
			return err
		}
		if len(deletedIDs) > 0 {
			if err := database.DeleteResourceReferencesByOwnersTx(db, storagedto.ResourceReferenceOwnerVideoLog, deletedIDs); err != nil {
				return err
			}
		}
		if len(deletedIDs) < generationLogDeleteBatchSize {
			return nil
		}
	}
}

func (store *Store) ListImageGenerationLogs(userID string, limit int) ([]generationmodel.ImageGenerationLog, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 500
	}
	var logs []generationmodel.ImageGenerationLog
	err = visibleGenerationLogQuery(db, userID, "image_generation_logs").Order("created_at DESC").Limit(limit).Find(&logs).Error
	return logs, err
}

// UpsertImageGenerationLogs 批量写入/更新图片作品历史：按批一次性预查已有/已软删键并批量 upsert，消除循环 4N 查询与逐条字节重算。
func (store *Store) UpsertImageGenerationLogs(userID string, logs []generationmodel.ImageGenerationLog) error {
	if len(logs) == 0 {
		return nil
	}
	db := store.DB()
	for start := 0; start < len(logs); start += generationLogUpsertBatchSize {
		end := start + generationLogUpsertBatchSize
		if end > len(logs) {
			end = len(logs)
		}
		if err := upsertImageGenerationLogsBatch(db, userID, logs[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func upsertImageGenerationLogsBatch(db *gorm.DB, userID string, batch []generationmodel.ImageGenerationLog) error {
	keySet := make(map[string]struct{}, len(batch)*3)
	allKeys := make([]string, 0, len(batch)*3)
	addKey := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		if _, dup := keySet[v]; dup {
			return
		}
		keySet[v] = struct{}{}
		allKeys = append(allKeys, v)
	}
	valid := make([]generationmodel.ImageGenerationLog, 0, len(batch))
	for _, item := range batch {
		if strings.TrimSpace(item.ID) == "" {
			continue
		}
		valid = append(valid, item)
		addKey(item.ID)
		addKey(item.TaskID)
		addKey(item.ImageID)
	}
	if len(valid) == 0 {
		return nil
	}
	var existingRows []generationmodel.ImageGenerationLog
	if err := db.Where("user_id = ? AND (id IN ? OR task_id IN ? OR image_id IN ?)", userID, allKeys, allKeys, allKeys).
		Find(&existingRows).Error; err != nil {
		return err
	}
	deletedKeys := make(map[string]struct{}, len(existingRows))
	byID := make(map[string]string, len(existingRows)+len(valid))
	byTaskID := make(map[string]string, len(existingRows)+len(valid))
	byImageID := make(map[string]string, len(existingRows)+len(valid))
	for _, row := range existingRows {
		if row.DeletedAt != "" {
			for _, k := range generationLogIdentityValues(row.ID, row.TaskID, row.ImageID) {
				deletedKeys[k] = struct{}{}
			}
			continue
		}
		byID[row.ID] = row.ID
		if row.TaskID != "" {
			if _, ok := byTaskID[row.TaskID]; !ok {
				byTaskID[row.TaskID] = row.ID
			}
		}
		if row.ImageID != "" {
			if _, ok := byImageID[row.ImageID]; !ok {
				byImageID[row.ImageID] = row.ID
			}
		}
	}
	order := make([]string, 0, len(valid))
	merged := make(map[string]generationmodel.ImageGenerationLog, len(valid))
	for _, item := range valid {
		deleted := false
		for _, k := range generationLogIdentityValues(item.ID, item.TaskID, item.ImageID) {
			if _, ok := deletedKeys[k]; ok {
				deleted = true
				break
			}
		}
		if deleted {
			continue
		}
		if existingID, ok := byID[item.ID]; ok {
			item.ID = existingID
		} else if item.TaskID != "" {
			if existingID, ok := byTaskID[item.TaskID]; ok {
				item.ID = existingID
			} else if item.ImageID != "" {
				if existingID, ok := byImageID[item.ImageID]; ok {
					item.ID = existingID
				}
			}
		} else if item.ImageID != "" {
			if existingID, ok := byImageID[item.ImageID]; ok {
				item.ID = existingID
			}
		}
		item.UserID = userID
		item.DeletedAt = ""
		item.StorageBytes = int64(len(item.PayloadJSON))
		byID[item.ID] = item.ID
		if item.TaskID != "" {
			byTaskID[item.TaskID] = item.ID
		}
		if item.ImageID != "" {
			byImageID[item.ImageID] = item.ID
		}
		if _, exists := merged[item.ID]; !exists {
			order = append(order, item.ID)
		}
		merged[item.ID] = item
	}
	if len(order) == 0 {
		return nil
	}
	toUpsert := make([]generationmodel.ImageGenerationLog, 0, len(order))
	for _, id := range order {
		toUpsert = append(toUpsert, merged[id])
	}
	// 主键冲突仅更新归属同一用户的记录，防止跨用户覆盖，并同事务维护结构化 resource_references。
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"task_id", "image_id", "status", "payload_json", "created_at", "updated_at", "deleted_at", "storage_bytes",
			}),
			Where: clause.Where{Exprs: []clause.Expression{
				clause.Eq{Column: "image_generation_logs.user_id", Value: userID},
			}},
		}).CreateInBatches(&toUpsert, 100).Error; err != nil {
			return err
		}
		byOwner := make(map[string][]string, len(toUpsert))
		for _, item := range toUpsert {
			ids := sharedassets.ExtractResourceIDsFromTexts(item.PayloadJSON)
			ids = append(ids, sharedassets.ExtractResourceIDsFromDirectValues(item.ImageID)...)
			byOwner[item.ID] = ids
		}
		return database.ReplaceBatchResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerImageLog, userID, byOwner, time.Now().UTC())
	})
}

func (store *Store) SoftDeleteImageGenerationLog(userID string, id string, deletedAt string) error {
	db := store.DB()
	var log generationmodel.ImageGenerationLog
	if err := db.Where("user_id = ? AND (id = ? OR task_id = ? OR image_id = ?)", userID, id, id, id).First(&log).Error; err != nil {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&log).Updates(map[string]any{
			"deleted_at":    deletedAt,
			"updated_at":    deletedAt,
			"payload_json":  "",
			"storage_bytes": 0,
		}).Error; err != nil {
			return err
		}
		return database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerImageLog, log.ID)
	})
}

func (store *Store) SoftDeleteImageGenerationLogs(userID string, ids []string, deletedAt string) error {
	db := store.DB()
	keys := generationLogIdentityValues(ids...)
	if len(keys) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var matchedIDs []string
		if err := tx.Model(&generationmodel.ImageGenerationLog{}).
			Where("user_id = ? AND (id IN ? OR task_id IN ? OR image_id IN ?)", userID, keys, keys, keys).
			Pluck("id", &matchedIDs).Error; err != nil {
			return err
		}
		if len(matchedIDs) == 0 {
			return nil
		}
		if err := tx.Model(&generationmodel.ImageGenerationLog{}).
			Where("user_id = ? AND id IN ?", userID, matchedIDs).
			Updates(map[string]any{
				"deleted_at":    deletedAt,
				"updated_at":    deletedAt,
				"payload_json":  "",
				"storage_bytes": 0,
			}).Error; err != nil {
			return err
		}
		return database.DeleteResourceReferencesByOwnersTx(tx, storagedto.ResourceReferenceOwnerImageLog, matchedIDs)
	})
}

// CleanupDeletedImageGenerationLogs 按每批 1000 行循环清理到期软删图片作品历史，避免整表长锁并响应上下文取消。
func (store *Store) CleanupDeletedImageGenerationLogs(before string) error {
	db := store.DB()
	var ctx context.Context
	if db.Statement != nil {
		ctx = db.Statement.Context
	}
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		var deletedIDs []string
		if err := db.Raw(
			`DELETE FROM image_generation_logs WHERE ctid IN (SELECT ctid FROM image_generation_logs WHERE deleted_at <> ? AND deleted_at < ? LIMIT ?) RETURNING id`,
			"", before, generationLogDeleteBatchSize,
		).Scan(&deletedIDs).Error; err != nil {
			return err
		}
		if len(deletedIDs) > 0 {
			if err := database.DeleteResourceReferencesByOwnersTx(db, storagedto.ResourceReferenceOwnerImageLog, deletedIDs); err != nil {
				return err
			}
		}
		if len(deletedIDs) < generationLogDeleteBatchSize {
			return nil
		}
	}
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
