package repository

import (
	database "mfncanvas/internal/platform/database"
	"strings"

	"gorm.io/gorm"
)

func apiCallStorageBytesExpr(db *gorm.DB) string {
	return database.TextBytesExpr(db, "request_body", "response_body", "error")
}

// recomputeAPICallLogStorageBytes 是 API 日志数据配额列的唯一更新入口。
func recomputeAPICallLogStorageBytes(db *gorm.DB, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	return db.Exec(`UPDATE api_call_logs SET storage_bytes = `+apiCallStorageBytesExpr(db)+` WHERE id = ?`, id).Error
}

// SumUserAPICallLogBytes 汇总账号请求日志本体字节，供任务数据配额与用量展示使用。
func (store *Store) SumUserAPICallLogBytes(userID string) (int64, error) {
	var total int64
	err := store.DB().Raw(`SELECT COALESCE(SUM(storage_bytes),0) FROM api_call_logs WHERE user_id = ?`, userID).Scan(&total).Error
	return total, err
}
