package service

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
)

// TestRequireStorageWritableInTxRejectsNilTxAndReusesSingleConnPool 验证 BLK-15：
//  1. RequireStorageWritableInTx 收到 nil tx 必须显式报错，绝不静默回退外层 svc.store；
//  2. 在单连接池（SetMaxOpenConns(1)）的持锁事务内调用 RequireStorageWritableInTx（缓存冷启），
//     100% 复用当前 tx，绝不逃逸外层连接池导致自死锁。
func TestRequireStorageWritableInTxRejectsNilTxAndReusesSingleConnPool(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{runtime: storagedto.RuntimePolicy{
			Resource: storagedto.RuntimeResourcePolicy{StoredFileGB: 1},
		}},
	})
	if err := svc.RequireStorageWritableInTx(nil, "u-nil-tx"); err == nil {
		t.Fatal("RequireStorageWritableInTx(nil, ...) must fail instead of falling back to svc.store")
	}

	sqlDB, err := store.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// 事务内先触发一次写锁，再校验存储写准入：若逃逸外层连接池在 MaxOpenConns=1 下必死锁超时。
			if err := storagerepository.LockResourceOwnerTx(tx, "u-single-conn"); err != nil {
				return err
			}
			return svc.RequireStorageWritableInTx(tx, "u-single-conn")
		})
	}()
	select {
	case txErr := <-done:
		if txErr != nil {
			t.Fatalf("RequireStorageWritableInTx on single-conn pool tx failed: %v", txErr)
		}
	case <-ctx.Done():
		t.Fatal("RequireStorageWritableInTx deadlocked on single-connection pool")
	}
}

// TestMarkUserStorageOverLimitConcurrentNo25P02 验证 HIGH-26：
// 并发事务同时调用 MarkUserStorageOverLimit 时，ON CONFLICT DO NOTHING 不会引发 23505 污染 PG 事务（25P02），
// 同事务后续查询可正常执行且宽限起点完整落库。
func TestMarkUserStorageOverLimitConcurrentNo25P02(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			errs[idx] = store.Transaction(func(tx *gorm.DB) error {
				repo := storagerepository.NewStore(tx)
				if err := repo.MarkUserStorageOverLimit("u-overlimit-race", now); err != nil {
					return err
				}
				// 同事务继续执行 SQL：若此前发生未处理的 23505，此处必报 SQLSTATE 25P02。
				_, err := repo.GetUserStorageState("u-overlimit-race")
				return err
			})
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed (possible 23505/25P02): %v", i, err)
		}
	}
	state, err := storagerepository.NewStore(store).GetUserStorageState("u-overlimit-race")
	if err != nil || state == nil || state.OverLimitSince == "" {
		t.Fatalf("over_limit_since missing after concurrent mark: state=%+v err=%v", state, err)
	}
}

// TestComputeAccountFileStorageUsagePropagatesClearOverLimitError 验证 HIGH-26：
// 清理超额标记（ClearUserStorageOverLimit）失败时必须向上返回错误，严禁静默吞错留下 25P02 污染。
func TestComputeAccountFileStorageUsagePropagatesClearOverLimitError(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).MarkUserStorageOverLimit("u-clear-err", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	// 对 user_storage_states 附加只读触发器，使 ClearUserStorageOverLimit 的 UPDATE 显式失败而读取正常。
	if err := store.Exec(`
CREATE OR REPLACE FUNCTION deny_user_storage_states_update() RETURNS trigger AS $$
BEGIN
	RAISE EXCEPTION 'simulated clear over_limit failure';
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_deny_user_storage_states_update
BEFORE UPDATE ON user_storage_states
FOR EACH ROW EXECUTE FUNCTION deny_user_storage_states_update();
`).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{runtime: storagedto.RuntimePolicy{
			Resource: storagedto.RuntimeResourcePolicy{StoredFileGB: 1},
		}},
	})
	var state storagemodel.UserStorageState
	if err := store.Where("user_id = ?", "u-clear-err").First(&state).Error; err != nil || state.OverLimitSince == "" {
		t.Fatalf("seed state missing: %+v err=%v", state, err)
	}
	if _, err := svc.ComputeAccountFileStorageUsage("u-clear-err", now, true); err == nil {
		t.Fatal("ClearUserStorageOverLimit failure must propagate instead of being silently ignored")
	}
}
