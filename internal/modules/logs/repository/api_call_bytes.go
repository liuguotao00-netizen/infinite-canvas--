package repository

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	database "mfncanvas/internal/platform/database"
	"strings"

	"gorm.io/gorm"
)

func apiCallStorageBytesExpr(db *gorm.DB) string {
	return database.TextBytesExpr(db, "request_body", "response_body", "error")
}

// computeAPICallLogStorageBytes 在 Go 写入前一次性计算日志 UTF-8 字节数，
// 与 PostgreSQL OCTET_LENGTH 口径一致，避免 INSERT 后二次 UPDATE 破坏 PG HOT。
func computeAPICallLogStorageBytes(item logsdto.ApiCallLog) int64 {
	return int64(len(item.RequestBody) + len(item.ResponseBody) + len(item.Error))
}

// recomputeAPICallLogStorageBytes 是 API 日志局部更新后重算数据配额列的入口。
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
