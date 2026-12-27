package database

import (
	"context"
	"database/sql"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync/atomic"
	"testing"
	"time"
)

func TestAdvisoryLockKeyDeterministicAndScoped(t *testing.T) {
	k1 := AdvisoryLockKey("public", "storage-capacity")
	k2 := AdvisoryLockKey("public", "storage-capacity")
	if k1 != k2 {
		t.Fatalf("expected deterministic key, got %d vs %d", k1, k2)
	}
	if k1 == AdvisoryLockKey("other_schema", "storage-capacity") {
		t.Fatal("expected different schemas to derive distinct advisory lock keys")
	}
	if k1 == AdvisoryLockKey("public", "api-log-cleanup") {
		t.Fatal("expected different lock names to derive distinct advisory lock keys")
	}
}

func TestTryWithAdvisoryLockConcurrentExclusion(t *testing.T) {
	db := testdb.OpenTestDB(t)
	lockName := "test-concurrent-worker"

	acquiredA := make(chan struct{})
	releaseA := make(chan struct{})
	doneA := make(chan error, 1)

	go func() {
		ok, err := TryWithAdvisoryLock(context.Background(), db, lockName, func(context.Context) error {
			close(acquiredA)
			<-releaseA
			return nil
		})
		if err != nil {
			doneA <- err
			return
		}
		if !ok {
			doneA <- errors.New("connection A failed to acquire advisory lock")
			return
		}
		doneA <- nil
	}()

	select {
	case <-acquiredA:
	case err := <-doneA:
		t.Fatalf("connection A exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for connection A to acquire advisory lock")
	}

	// 连接 A 持有锁期间，连接 B 必须立即返回 acquired=false 且不执行回调。
	var ranB atomic.Bool
	okB, errB := TryWithAdvisoryLock(context.Background(), db, lockName, func(context.Context) error {
		ranB.Store(true)
		return nil
	})
	if errB != nil {
		t.Fatalf("connection B TryWithAdvisoryLock error: %v", errB)
	}
	if okB {
		t.Fatal("expected connection B to be excluded while connection A holds lock")
	}
	if ranB.Load() {
		t.Fatal("connection B callback must not run when lock is held")
	}

	// 不同锁名互不互斥。
	var ranOther atomic.Bool
	okOther, errOther := TryWithAdvisoryLock(context.Background(), db, lockName+"-other", func(context.Context) error {
		ranOther.Store(true)
		return nil
	})
	if errOther != nil || !okOther || !ranOther.Load() {
		t.Fatalf("unrelated lock should succeed: ok=%v ran=%v err=%v", okOther, ranOther.Load(), errOther)
	}

	// 连接 A 释放后，连接 B 可重新获取锁并执行。
	close(releaseA)
	if err := <-doneA; err != nil {
		t.Fatalf("connection A failed: %v", err)
	}

	var ranC atomic.Bool
	okC, errC := TryWithAdvisoryLock(context.Background(), db, lockName, func(context.Context) error {
		ranC.Store(true)
		return nil
	})
	if errC != nil {
		t.Fatalf("connection C TryWithAdvisoryLock error: %v", errC)
	}
	if !okC || !ranC.Load() {
		t.Fatalf("expected connection C to acquire lock after A released: ok=%v ran=%v", okC, ranC.Load())
	}
}

func TestTryWithAdvisoryLockUnlocksWhenContextCancelled(t *testing.T) {
	db := testdb.OpenTestDB(t)
	lockName := "test-cancel-unlock"

	ctx, cancel := context.WithCancel(context.Background())
	wantErr := errors.New("cancelled work")
	ok, err := TryWithAdvisoryLock(ctx, db, lockName, func(context.Context) error {
		cancel()
		return wantErr
	})
	if !ok || !errors.Is(err, wantErr) {
		t.Fatalf("first run ok=%v err=%v, want ok=true err=%v", ok, err, wantErr)
	}

	// 即便上次持有者的 ctx 已取消，解锁也必须在同一连接上通过 WithoutCancel 完成，后续调用可立即重获锁。
	var ranNext atomic.Bool
	okNext, errNext := TryWithAdvisoryLock(context.Background(), db, lockName, func(context.Context) error {
		ranNext.Store(true)
		return nil
	})
	if errNext != nil || !okNext || !ranNext.Load() {
		t.Fatalf("reacquire after cancelled ctx failed: ok=%v ran=%v err=%v", okNext, ranNext.Load(), errNext)
	}
}

func TestTryWithAdvisoryLockDiscardsConnOnUnlockFailure(t *testing.T) {
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, _ := testdb.CreateIsolatedTestSchema(t, baseDSN)
	db, err := OpenWithPoolConfig("postgres", tenantDSN, PoolConfig{
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatalf("open isolated postgres: %v", err)
	}
	t.Cleanup(func() { _ = Close(db) })

	// 另开一条独立连接池用于验证原连接被销毁后，其他连接可以立即获取同一把咨询锁。
	dbOther, err := OpenWithPoolConfig("postgres", tenantDSN, PoolConfig{
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatalf("open second isolated postgres: %v", err)
	}
	t.Cleanup(func() { _ = Close(dbOther) })

	lockName := "test-discard-conn-on-unlock-fail"
	var firstPID int
	// 故障注入：模拟 pg_advisory_unlock 失败/超时且未实际解锁。
	// 若未通过 driver.ErrBadConn 销毁物理连接，连接归还连接池后仍持续持有会话锁，另一连接将无法获锁。
	ok, err := tryWithAdvisoryLock(
		context.Background(),
		db,
		lockName,
		func(unlockCtx context.Context, conn *sql.Conn, _ int64) error {
			if scanErr := conn.QueryRowContext(unlockCtx, `SELECT pg_backend_pid()`).Scan(&firstPID); scanErr != nil {
				t.Errorf("query first backend pid failed: %v", scanErr)
			}
			return context.DeadlineExceeded
		},
		func(context.Context) error {
			return nil
		},
	)
	if err != nil || !ok {
		t.Fatalf("first tryWithAdvisoryLock ok=%v err=%v, want ok=true err=nil", ok, err)
	}
	if firstPID <= 0 {
		t.Fatalf("expected valid first backend pid, got %d", firstPID)
	}

	// 验证原连接池中的物理连接已被销毁并重建（后端 PID 必须变化）。
	var secondPID int
	if err := db.Raw(`SELECT pg_backend_pid()`).Scan(&secondPID).Error; err != nil {
		t.Fatalf("query second backend pid failed: %v", err)
	}
	if secondPID == firstPID {
		t.Fatalf("dirty physical connection was returned to pool instead of discarded: pid=%d", secondPID)
	}

	// 验证另一条独立连接可以立即获取同一把咨询锁（原会话断开已由 PG 自动释放锁）。
	var ranOther atomic.Bool
	okOther, errOther := TryWithAdvisoryLock(context.Background(), dbOther, lockName, func(context.Context) error {
		ranOther.Store(true)
		return nil
	})
	if errOther != nil || !okOther || !ranOther.Load() {
		t.Fatalf("other connection failed to acquire lock after dirty conn discard: ok=%v ran=%v err=%v", okOther, ranOther.Load(), errOther)
	}
}

func TestStatementTimeoutSessionLockerDiscardsConnOnResetFailure(t *testing.T) {
	ctx := context.Background()
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, _ := testdb.CreateIsolatedTestSchema(t, baseDSN)
	db, err := OpenWithPoolConfig("postgres", tenantDSN, PoolConfig{
		MaxOpenConns:       1,
		MaxIdleConns:       1,
		StatementTimeoutMS: 100,
	})
	if err != nil {
		t.Fatalf("open isolated postgres: %v", err)
	}
	t.Cleanup(func() { _ = Close(db) })

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB(): %v", err)
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		t.Fatalf("sqlDB.Conn: %v", err)
	}

	locker := statementTimeoutSessionLocker{
		resetFn: func(resetCtx context.Context, _ *sql.Conn) error {
			// 验证 SessionUnlock 为 RESET 提供了独立的有限超时（即便调用方 ctx 已取消）。
			if _, hasDeadline := resetCtx.Deadline(); !hasDeadline {
				return errors.New("expected bounded timeout on reset context")
			}
			return context.DeadlineExceeded
		},
	}

	if err := locker.SessionLock(ctx, conn); err != nil {
		_ = conn.Close()
		t.Fatalf("SessionLock failed: %v", err)
	}
	var firstPID int
	var disabledTimeout string
	if err := conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&firstPID); err != nil {
		_ = conn.Close()
		t.Fatalf("query first pid: %v", err)
	}
	if err := conn.QueryRowContext(ctx, `SHOW statement_timeout`).Scan(&disabledTimeout); err != nil {
		_ = conn.Close()
		t.Fatalf("show disabled statement_timeout: %v", err)
	}
	if disabledTimeout != "0" {
		_ = conn.Close()
		t.Fatalf("statement_timeout during lock = %q, want 0", disabledTimeout)
	}

	// 即便传入已取消的 ctx，SessionUnlock 也应使用独立 5s 超时执行 RESET；注入失败后必须销毁物理连接。
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	unlockErr := locker.SessionUnlock(cancelledCtx, conn)
	_ = conn.Close()
	if !errors.Is(unlockErr, context.DeadlineExceeded) {
		t.Fatalf("SessionUnlock err = %v, want context.DeadlineExceeded", unlockErr)
	}

	// 再次从同一个单连接池获取连接，验证物理连接已重建且 statement_timeout 恢复为 100ms（未被 0 污染）。
	var secondPID int
	if err := db.Raw(`SELECT pg_backend_pid()`).Scan(&secondPID).Error; err != nil {
		t.Fatalf("query second pid: %v", err)
	}
	if secondPID == firstPID {
		t.Fatalf("dirty migration connection with statement_timeout=0 was reused: pid=%d", secondPID)
	}
	var restoredTimeout string
	if err := db.Raw(`SHOW statement_timeout`).Scan(&restoredTimeout).Error; err != nil {
		t.Fatalf("show restored statement_timeout: %v", err)
	}
	if restoredTimeout != "100ms" {
		t.Fatalf("statement_timeout on new pooled conn = %q, want 100ms", restoredTimeout)
	}
}
