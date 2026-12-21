package service

import (
	"context"
	settingssvc "mfncanvas/internal/modules/settings/service"

	gorm "gorm.io/gorm"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"time"
)

const StorageOverLimitGracePeriod = 7 * 24 * time.Hour

func EffectiveFileQuotaBytes(store *gorm.DB, userID string, baseBytes int64, now time.Time) (total int64, granted int64, nextExpiry *time.Time, unlimited bool, err error) {
	granted, nextExpiry, err = storagerepository.NewStore(store).SumActiveStorageGrantBytes(userID, now)
	if err != nil {
		return 0, 0, nil, false, err
	}
	return settingssvc.CapStoredFileLimit(baseBytes + granted), granted, nextExpiry, false, nil
}

// StorageCapacityError 构造存储/配额业务错误：reason 是唯一稳定机器可读字段，HTTP 状态由 kernel 统一映射。
func StorageCapacityError(reason kernel.ErrorReason, message string) *kernel.AppError {
	return kernel.NewBusinessError(reason, message)
}

type AdmitSkipKey struct{}

// WithAdmitSkipped 标记上下文已完成容量预留（分片 complete 消费预留时跳过二次 admit）。
func WithAdmitSkipped(ctx context.Context) context.Context {
	return context.WithValue(ctx, AdmitSkipKey{}, true)
}
