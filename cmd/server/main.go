package main

import (
	"context"
	"log"

	"mfncanvas/internal/config"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/router"
	"mfncanvas/internal/service"
)

func main() {
	if err := config.Load(); err != nil {
		log.Fatal(err)
	}
	if err := service.InitPluginRuntime(); err != nil {
		log.Fatal(err)
	}
	if err := service.BootstrapModelChannels(); err != nil {
		log.Fatal(err)
	}
	if _, err := repository.Redis(); err != nil {
		log.Fatal(err)
	}
	if err := service.InitCanvasRealtime(); err != nil {
		log.Fatal(err)
	}
	if err := service.EnsureDefaultAdmin(); err != nil {
		log.Fatal(err)
	}
	service.StartSmsWorker()
	service.StartPaymentWorker()
	service.StartBillingWorker()
	if err := service.EnsureDefaultAgentSkills(); err != nil {
		log.Fatal(err)
	}
	if err := service.EnsureBuiltinTools(); err != nil {
		log.Fatal(err)
	}
	if err := service.EnsureDefaultOfficialCreativeWorkflows(); err != nil {
		log.Fatal(err)
	}
	service.StartCanvasProjectCleanupScheduler()
	service.StartResourceOffloadWorker(context.Background())
	service.StartResourceDeletionWorker(context.Background())
	// 硬切：统一 Task worker 负责声明式回查；多表 PlatformTask poller 已下线。
	service.StartTaskWorker()
	service.StartAPICallLogCleanupScheduler()
	go func() {
		if _, err := service.PrepareCanvasVideoFFmpeg(context.Background()); err != nil {
			log.Printf("准备视频分析 FFmpeg 失败: %v", err)
		}
	}()
	log.Fatal(router.New().Run(":" + config.Cfg.Port))
}
