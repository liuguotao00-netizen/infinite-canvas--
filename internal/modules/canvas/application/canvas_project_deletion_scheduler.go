package application

import (
	"context"
	"fmt"
	"log/slog"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"

	"time"

	"github.com/robfig/cron/v3"

	gorm "gorm.io/gorm"
)

const (
	// CanvasMutationReceiptRetention 画布变更回执保留 7 天，超过后由后台 worker 定期分批清理。
	CanvasMutationReceiptRetention    = 7 * 24 * time.Hour
	canvasMutationReceiptCleanupBatch = 1000
	canvasMutationReceiptCleanupTick  = time.Hour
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
// 启动时立即清理一轮，之后每小时按批执行，ctx 取消后立即退出。
func RunCanvasMutationReceiptCleanupWorker(projects CanvasProjects, ctx context.Context) error {
	runOnce := func() {
		if _, err := CleanupExpiredCanvasMutationReceipts(ctx, projects.Store, CanvasMutationReceiptRetention); err != nil && ctx.Err() == nil {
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

// RunCanvasProjectCleanupScheduler 运行归档素材定期清理调度器。
// 启动时先清理一轮，之后按 cron 计划执行；ctx 取消后停止调度并等待在途任务（最多 5 秒）。
func RunCanvasProjectCleanupScheduler(projects CanvasProjects, ctx context.Context, cleanupArchived func(*gorm.DB) error) error {
	if err := cleanupArchived(projects.Store); err != nil {
		slog.Warn(fmt.Sprintf("cleanup archived assets failed err=%v", err))
	}

	scheduler := cron.New()
	if _, err := scheduler.AddFunc(
		canvassvc.CanvasProjectCleanupCron,
		func() {
			if err := cleanupArchived(projects.Store); err != nil {
				slog.Warn(fmt.Sprintf("cleanup archived assets failed err=%v", err))
			}
		},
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
