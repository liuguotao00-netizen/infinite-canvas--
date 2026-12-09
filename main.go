package main

import (
	"context"
	"log"

	"mfncanvas/config"
	"mfncanvas/handler"
	"mfncanvas/repository"
	"mfncanvas/router"
	"mfncanvas/service"
)

func main() {
	if err := config.Load(); err != nil {
		log.Fatal(err)
	}
	if _, err := repository.Redis(); err != nil {
		log.Fatal(err)
	}
	if err := service.EnsureDefaultAdmin(); err != nil {
		log.Fatal(err)
	}
	service.StartSmsWorker()
	if err := service.EnsureDefaultAgentSkills(); err != nil {
		log.Fatal(err)
	}
	if err := service.EnsureDefaultOfficialCreativeWorkflows(); err != nil {
		log.Fatal(err)
	}
	service.StartCanvasProjectCleanupScheduler()
	service.StartStorageOffloadWorker(context.Background())
	handler.StartVideoTaskPoller()
	go func() {
		if _, err := service.PrepareCanvasVideoFFmpeg(context.Background()); err != nil {
			log.Printf("准备视频分析 FFmpeg 失败: %v", err)
		}
	}()
	log.Fatal(router.New().Run(":" + config.Cfg.Port))
}
