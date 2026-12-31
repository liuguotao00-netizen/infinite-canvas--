package application

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/robfig/cron/v3"
	gorm "gorm.io/gorm"

	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/database"
)

const (
	// CanvasMutationReceiptRetention 画布变更回执保留 7 天，超过后由后台 worker 定期分批清理。
	CanvasMutationReceiptRetention    = 7 * 24 * time.Hour
	canvasMutationReceiptCleanupBatch = 1000
	canvasMutationReceiptCleanupTick  = time.Hour
	canvasMutationReceiptCleanupLock  = "canvas-mutation-receipt-cleanup"
	canvasArchivedAssetsCleanupLock   = "canvas-archived-assets-cleanup"
)

// CleanupExpiredCanvasMutationReceipts 分批删除超过 retention（默认 7 天）的画布变更回执，返回删除总行数。
func CleanupExpiredCanvasMutationReceipts(ctx context.Context, store *gorm.DB, retention time.Duration) (int64, error) {
	if store == nil {
		return 0, nil
	}
	if retention <= 0 {
		retention = CanvasMutationReceiptRetention
	}
	cutoff := time.Now().UTC().Add(-retention)
	repo := canvasrepo.NewStore(store).WithContext(ctx)
	var total int64
	for {
		if ctx != nil && ctx.Err() != nil {
			return total, ctx.Err()
		}
		deleted, err := repo.DeleteExpiredCanvasMutationReceipts(cutoff, canvasMutationReceiptCleanupBatch)
		if err != nil {
			return total, err
		}
		total += deleted
		if deleted < canvasMutationReceiptCleanupBatch {
			return total, nil
		}
	}
}

// RunCanvasMutationReceiptCleanupWorker 定期清理超过 7 天的过期画布变更回执：
// 启动时立即清理一轮，之后每小时经 PG 咨询锁互斥按批执行，ctx 取消后立即退出。
func RunCanvasMutationReceiptCleanupWorker(projects CanvasProjects, ctx context.Context) error {
	runOnce := func() {
		if ctx.Err() != nil || projects.Store == nil {
			return
		}
		// 多实例部署下通过 PG 会话级非阻塞咨询锁互斥清理过期回执，避免同刻重复扫表。
		if _, err := database.TryWithAdvisoryLock(ctx, projects.Store, canvasMutationReceiptCleanupLock, func(lockCtx context.Context) error {
			_, cleanErr := CleanupExpiredCanvasMutationReceipts(lockCtx, projects.Store, CanvasMutationReceiptRetention)
			return cleanErr
		}); err != nil && ctx.Err() == nil {
			slog.Warn("cleanup expired canvas mutation receipts failed", "err", err)
		}
	}
	runOnce()
	ticker := time.NewTicker(canvasMutationReceiptCleanupTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			runOnce()
		}
	}
}

// RunCanvasProjectCleanupScheduler 运行归档素材定期清理调度器：
// 启动时先清理一轮，之后按 cron 计划经 PG 咨询锁互斥执行并向 cleanupArchived 透传 ctx；
// ctx 取消后停止调度并等待在途任务（最多 5 秒）。
func RunCanvasProjectCleanupScheduler(projects CanvasProjects, ctx context.Context, cleanupArchived func(*gorm.DB) error) error {
	runArchivedCleanup := func() {
		if ctx.Err() != nil || projects.Store == nil || cleanupArchived == nil {
			return
		}
		if _, err := database.TryWithAdvisoryLock(ctx, projects.Store, canvasArchivedAssetsCleanupLock, func(lockCtx context.Context) error {
			return cleanupArchived(projects.Store.WithContext(lockCtx))
		}); err != nil && ctx.Err() == nil {
			slog.Warn(fmt.Sprintf("cleanup archived assets failed err=%v", err))
		}
	}
	runArchivedCleanup()

	scheduler := cron.New()
	if _, err := scheduler.AddFunc(
		canvassvc.CanvasProjectCleanupCron,
		runArchivedCleanup,
	); err != nil {
		slog.Warn(fmt.Sprintf("add canvas project cleanup cron failed err=%v", err))
		<-ctx.Done()
		return nil
	}
	scheduler.Start()
	<-ctx.Done()
	stopCtx := scheduler.Stop()
	stopTimer := time.NewTimer(5 * time.Second)
	defer stopTimer.Stop()
	select {
	case <-stopCtx.Done():
	case <-stopTimer.C:
	}
	return nil
}
