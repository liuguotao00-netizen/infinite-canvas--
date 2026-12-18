package service

import (
	"os"
	"path/filepath"
	"strconv"

	"mfncanvas/internal/config"
)

func init() {
	// repository.DB 在 DSN 为空时会把查询串当成文件名，在包目录留下
	// "?_pragma=..."。下次整包测试会撞上 users.username / model_channels.id。
	// sqlite :memory: 加 WAL 后多连接看不到同一份 schema；共享内存库又会和
	// journal_mode(WAL) 互相卡住。测试改用进程级临时文件库。
	if config.Cfg.StorageDriver == "" {
		config.Cfg.StorageDriver = "sqlite"
	}
	if config.Cfg.DatabaseDSN == "" {
		config.Cfg.DatabaseDSN = filepath.Join(os.TempDir(), "mfncanvas-service-tests-"+strconv.Itoa(os.Getpid())+".db")
	}
}
