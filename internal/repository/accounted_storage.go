package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/model"
)

const storageBytesBackfillKey = "meta:accounted_storage_bytes_v1"

const taskStorageBytesExpr = `LENGTH(COALESCE(prompt,''))+LENGTH(COALESCE(input_json,''))+LENGTH(COALESCE(result_json,''))+LENGTH(COALESCE(error,''))+LENGTH(COALESCE(text_draft,''))`

const apiCallStorageBytesExpr = `LENGTH(COALESCE(request_body,''))+LENGTH(COALESCE(response_body,''))+LENGTH(COALESCE(error,''))`

const generationLogStorageBytesExpr = `CASE WHEN COALESCE(deleted_at,'') <> '' THEN 0 ELSE LENGTH(COALESCE(payload_json,'')) END`

func recomputeTaskStorageBytes(db *gorm.DB, taskID string) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil
	}
	return db.Exec(`UPDATE tasks SET storage_bytes = `+taskStorageBytesExpr+` WHERE id = ?`, taskID).Error
}

func recomputeAPICallLogStorageBytes(db *gorm.DB, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	return db.Exec(`UPDATE api_call_logs SET storage_bytes = `+apiCallStorageBytesExpr+` WHERE id = ?`, id).Error
}

// EnsureAccountedStorageBytesBackfilled 将历史行一次性回填 storage_bytes，避免配额查询扫大字段。
func EnsureAccountedStorageBytesBackfilled(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	var marker model.Setting
	err := db.Where("key = ?", storageBytesBackfillKey).First(&marker).Error
	if err == nil {
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err := db.Exec(`UPDATE tasks SET storage_bytes = ` + taskStorageBytesExpr).Error; err != nil {
		return err
	}
	if err := db.Exec(`UPDATE image_generation_logs SET storage_bytes = ` + generationLogStorageBytesExpr).Error; err != nil {
		return err
	}
	if err := db.Exec(`UPDATE video_generation_logs SET storage_bytes = ` + generationLogStorageBytesExpr).Error; err != nil {
		return err
	}
	if err := db.Exec(`UPDATE api_call_logs SET storage_bytes = ` + apiCallStorageBytesExpr).Error; err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	payload, _ := json.Marshal(map[string]string{"at": now})
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&model.Setting{
		Key:       model.SettingKey(storageBytesBackfillKey),
		Value:     payload,
		CreatedAt: now,
		UpdatedAt: now,
	}).Error
}