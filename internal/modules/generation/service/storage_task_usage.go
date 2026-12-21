package service

import (
	repo "mfncanvas/internal/modules/generation/repository"

	"gorm.io/gorm"
)

// TaskStorageUsageChecked 返回可见历史任务字节与条数；任一项失败都向上返回。
func TaskStorageUsageChecked(db *gorm.DB, userID string) (bytes, count int64, err error) {
	store := repo.NewStore(db)
	bytes, err = store.SumUserTaskBytes(userID)
	if err != nil {
		return 0, 0, err
	}
	count, err = store.CountUserTasks(userID)
	if err != nil {
		return 0, 0, err
	}
	return bytes, count, nil
}
