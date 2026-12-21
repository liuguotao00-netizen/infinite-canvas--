package database

import (
	"path/filepath"
	"testing"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// ensureTestEncryptionKey 为临时测试库补齐进程内测试密钥，避免加密边界测试误用空配置。
func ensureTestEncryptionKey(t testing.TB) {
	t.Helper()
	if config.Cfg.DataEncryptKey != "" {
		return
	}
	previous := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "mfncanvas-open-test-db-key"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = previous })
}

// OpenTestDB 在 t.TempDir() 下创建 SQLite 临时库并执行全部 goose 迁移。
// 仅用于测试/临时库；生产启动路径禁止 AutoMigrate，统一走 cmd/migrate up。
func OpenTestDB(t testing.TB) *gorm.DB {
	t.Helper()
	ensureTestEncryptionKey(t)
	db, err := Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := Up(kernel.RootContext(), db); err != nil {
		_ = Close(db)
		t.Fatalf("migrate test db: %v", err)
	}

	t.Cleanup(func() {
		_ = Close(db)
	})
	return db
}
