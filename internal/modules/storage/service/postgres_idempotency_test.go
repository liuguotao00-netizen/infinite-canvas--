package service

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	kernel "mfncanvas/internal/platform/kernel"
)

// TestPostgresConcurrentUploadKeyIdempotency 在隔离 schema 的 PostgreSQL 测试库验证
// OnConflict DoNothing 路径下并发同 uploadKey 不会触发事务中止或产生重复资源。
func TestPostgresConcurrentUploadKeyIdempotency(t *testing.T) {
	withTempDataDir(t)
	db := testdb.OpenTestDB(t)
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
	if err := db.Model(&storagemodel.Resource{}).Where("user_id = ? AND status = ?", userID, storagedto.ResourceStatusReady).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("pg resource count = %d err=%v", count, err)
	}
}
