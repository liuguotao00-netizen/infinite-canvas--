package service

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
)

// TestPostgresConcurrentUploadKeyIdempotency 在 TEST_DATABASE_DSN 指定的 PostgreSQL 测试库验证
// OnConflict DoNothing 路径下并发同 uploadKey 不会触发事务中止或产生重复资源。
func TestPostgresConcurrentUploadKeyIdempotency(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN 未设置，跳过 PostgreSQL 并发幂等测试")
	}
	withTempDataDir(t)
	previousKey := config.Cfg.DataEncryptKey
	if previousKey == "" {
		config.Cfg.DataEncryptKey = "mfncanvas-pg-test-key"
		t.Cleanup(func() { config.Cfg.DataEncryptKey = previousKey })
	}
	db, err := database.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := database.Up(kernel.RootContext(), db); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	userID := kernel.PrefixedID("pg-idem")
	users := &fakeStorageUsers{actor: Actor{ID: userID, Role: "user"}}
	app := localStorageService(t, db, users)
	payload := []byte("pg-same-content")
	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]string, 4)
	errs := make([]error, 4)
	for i := range ids {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			stored, err := app.UploadUserResourceContext(context.Background(), userID, "same.txt", "text/plain", payload, "pg-idem-key", 0, 0, 0)
			ids[index], errs[index] = stored.ID, err
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("pg concurrent upload[%d] failed: %v", i, errs[i])
		}
	}
	for i := range ids {
		if ids[i] == "" || ids[i] != ids[0] {
			t.Fatalf("pg concurrent upload ids mismatch: %v", ids)
		}
	}
	var count int64
	if err := db.Model(&storagedto.Resource{}).Where("user_id = ? AND status = ?", userID, storagedto.ResourceStatusReady).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("pg resource count = %d err=%v", count, err)
	}
}
