package service

import (
	"context"
	"time"

	gorm "gorm.io/gorm"

	logsrepository "mfncanvas/internal/modules/logs/repository"
	"mfncanvas/internal/platform/database"
)

const (
	DefaultAPILogCron      = "0 3 * * *"
	DefaultAPILogRetention = 14
)

// DeleteAPICallLogsOlderThanWithLock 在独立独占数据库连接上通过 PG 咨询锁（api-log-cleanup）
// 跨实例互斥执行分批独立小事务删除，并在每批事务提交后通过 onDereferenced 回收脱引资源；
// acquired=false 表示另一实例或任务正在执行清理。
func DeleteAPICallLogsOlderThanWithLock(
	store *gorm.DB,
	days int,
	onDereferenced func(ctx context.Context, userID string, resourceIDs []string) error,
) (int, bool, error) {
	if days <= 0 {
		days = DefaultAPILogRetention
	}
	ctx := context.Background()
	if store != nil && store.Statement != nil && store.Statement.Context != nil {
		ctx = store.Statement.Context
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	var removed int
	acquired, err := database.TryWithAdvisoryLock(ctx, store, "api-log-cleanup", func(lockCtx context.Context) error {
		count, deleteErr := logsrepository.NewStore(store.WithContext(lockCtx)).DeleteAPICallLogsBeforeWithRelease(cutoff, onDereferenced)
		if deleteErr != nil {
			return deleteErr
		}
		removed = count
		return nil
	})
	if err != nil || !acquired {
		return 0, acquired, err
	}
	return removed, true, nil
}

// DeleteAPICallLogsOlderThan 供定时周期清理 worker 调用：未抢到咨询锁时直接静默跳过返回 (0, nil)。
func DeleteAPICallLogsOlderThan(
	store *gorm.DB,
	days int,
	onDereferenced func(ctx context.Context, userID string, resourceIDs []string) error,
) (int, error) {
	removed, acquired, err := DeleteAPICallLogsOlderThanWithLock(store, days, onDereferenced)
	if err != nil || !acquired {
		return 0, err
	}
	return removed, nil
}
