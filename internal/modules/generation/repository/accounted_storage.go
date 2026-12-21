package repository

import (
	database "mfncanvas/internal/platform/database"
	"strings"

	"gorm.io/gorm"
)

func taskStorageBytesExpr(db *gorm.DB) string {
	return database.TextBytesExpr(db, "prompt", "input_json", "result_json", "error", "text_draft")
}

func generationLogStorageBytesExpr(db *gorm.DB) string {
	return "CASE WHEN COALESCE(deleted_at,'') <> '' THEN 0 ELSE " + database.TextBytesExpr(db, "payload_json") + " END"
}

// recomputeTaskStorageBytes 是任务数据配额列的唯一更新入口。
func recomputeTaskStorageBytes(db *gorm.DB, taskID string) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil
	}
	return db.Exec(`UPDATE tasks SET storage_bytes = `+taskStorageBytesExpr(db)+` WHERE id = ?`, taskID).Error
}

// recomputeGenerationLogStorageBytes 更新图片/视频作品记录的计费字节列；table 只能由内部常量传入。
func recomputeGenerationLogStorageBytes(db *gorm.DB, table, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	return db.Exec(`UPDATE `+table+` SET storage_bytes = `+generationLogStorageBytesExpr(db)+` WHERE id = ?`, id).Error
}
