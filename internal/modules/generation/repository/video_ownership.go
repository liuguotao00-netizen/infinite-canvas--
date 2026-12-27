package repository

import (
	"strings"

	generationmodel "mfncanvas/internal/modules/generation/model"
)

// UserOwnsVideoTask 判断视频任务是否归属该用户：id 可为本地任务 ID 或上游 provider_request_id。
func (store *Store) UserOwnsVideoTask(userID, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if strings.TrimSpace(userID) == "" || id == "" {
		return false, nil
	}
	var count int64
	err := userOwnedTaskQuery(store.DB().Model(&generationmodel.Task{}), userID).
		Where("type IN (?, ?) AND (id = ? OR provider_request_id = ?)", "video", "canvas_video", id, id).Count(&count).Error
	return count > 0, err
}
