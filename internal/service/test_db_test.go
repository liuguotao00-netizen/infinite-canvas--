package service

import "mfncanvas/internal/config"

func init() {
	// repository.DB 在 DSN 为空时会把查询串当成文件名，在包目录留下
	// "?_pragma=..."。下次整包测试会撞上 users.username / model_channels.id。
	if config.Cfg.StorageDriver == "" {
		config.Cfg.StorageDriver = "sqlite"
	}
	if config.Cfg.DatabaseDSN == "" {
		config.Cfg.DatabaseDSN = ":memory:"
	}
}
