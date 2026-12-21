package application

import (
	"context"
	"fmt"
	"log/slog"
	canvassvc "mfncanvas/internal/modules/canvas/service"

	"time"

	"github.com/robfig/cron/v3"

	gorm "gorm.io/gorm"
)

// RunCanvasProjectCleanupScheduler 运行画布项目与归档素材清理调度器。
// 启动时先清理一轮，之后按 cron 计划执行；ctx 取消后停止调度并等待在途任务（最多 5 秒）。
func RunCanvasProjectCleanupScheduler(store *gorm.DB, ctx context.Context, cleanupArchived func(*gorm.DB) error) error {
	canvassvc.CleanupExpiredCanvasProjects(store)
	if err := cleanupArchived(store); err != nil {
		slog.Warn(fmt.Sprintf("cleanup archived assets failed err=%v", err))
	}

	scheduler := cron.New()
	if _, err := scheduler.AddFunc(
		canvassvc.CanvasProjectCleanupCron,
		func() {
			canvassvc.CleanupExpiredCanvasProjects(store)
			if err := cleanupArchived(store); err != nil {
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
	select {
	case <-stopCtx.Done():
	case <-time.After(5 * time.Second):
	}
	return nil
}
