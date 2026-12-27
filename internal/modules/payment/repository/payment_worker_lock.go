package repository

import (
	"context"
	"errors"
	"strings"
	"time"
)

// TryWithAdvisoryLock 在独立数据库连接上以 PostgreSQL 会话级非阻塞咨询锁（pg_try_advisory_lock）
// 保护支付后台周期任务，确保多实例部署下同周期互斥、不重复查单/关单/对账；
// 锁键按 current_schema() 隔离，解锁固定在加锁同一连接执行并在结束前归还连接池。
func (store *Store) TryWithAdvisoryLock(ctx context.Context, lockName string, fn func(context.Context)) (bool, error) {
	if store == nil || store.db == nil {
		return false, errors.New("数据库连接无效")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	sqlDB, err := store.db.DB()
	if err != nil {
		return false, err
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()

	var schema string
	if err := conn.QueryRowContext(ctx, `SELECT COALESCE(current_schema(), 'public')`).Scan(&schema); err != nil {
		return false, err
	}
	key := "mfncanvas:payment_worker:" + strings.TrimSpace(schema) + ":" + strings.TrimSpace(lockName)

	var acquired bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, key).Scan(&acquired); err != nil {
		return false, err
	}
	if !acquired {
		return false, nil
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, key)
	}()
	if ctx.Err() == nil && fn != nil {
		fn(ctx)
	}
	return true, nil
}
