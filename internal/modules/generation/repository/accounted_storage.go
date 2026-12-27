package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	database "mfncanvas/internal/platform/database"
	"strings"

	"gorm.io/gorm"
)

func taskStorageBytesExpr(db *gorm.DB) string {
	return database.TextBytesExpr(db, "prompt", "input_json", "result_json", "error", "text_draft")
}

// computeTaskStorageBytes 在 Go 写入前一次性计算任务 UTF-8 字节数，
// 与 PostgreSQL OCTET_LENGTH 口径完全一致，避免 INSERT/SAVE 后同事务二次 UPDATE 破坏 PG HOT。
func computeTaskStorageBytes(task *generationdto.Task) int64 {
	if task == nil {
		return 0
	}
	return int64(len(task.Prompt) + len(task.InputJSON) + len(task.ResultJSON) + len(task.Error) + len(task.TextDraft))
}

// recomputeTaskStorageBytes 是任务局部列更新后重算数据配额列的入口。
func recomputeTaskStorageBytes(db *gorm.DB, taskID string) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil
	}
	return db.Exec(`UPDATE tasks SET storage_bytes = `+taskStorageBytesExpr(db)+` WHERE id = ?`, taskID).Error
}
