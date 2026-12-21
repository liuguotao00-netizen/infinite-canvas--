package repository

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
)

func (store *Store) CountAPICallLogsByUser(userID string) (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&logsdto.ApiCallLog{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}

// CountVisibleAPICallLogsByUser 统计计入配额的可见根日志（排除轮询、下载等内部请求）。
func (store *Store) CountVisibleAPICallLogsByUser(userID string) (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&logsdto.ApiCallLog{}).
		Where("user_id = ? AND COALESCE(request_kind, '') NOT IN ? AND method <> ?", userID, []string{"poll", "download", "upload", "local_save", "local_fallback", "offload", "register"}, "INTERNAL").
		Count(&total).Error
	return total, err
}
