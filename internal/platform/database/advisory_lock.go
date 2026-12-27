package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"hash/fnv"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
)

const advisoryLockUnlockTimeout = 5 * time.Second

// discardConn 通过返回 driver.ErrBadConn 标记当前 *sql.Conn 底层物理连接为已损坏，
// 促使 database/sql 在 conn.Close() 时强制销毁该物理连接而非归还连接池，
// 防止未释放的会话级咨询锁或被修改的会话参数（如 statement_timeout = 0）污染连接池。
func discardConn(conn *sql.Conn) {
	if conn == nil {
		return
	}
	_ = conn.Raw(func(any) error {
		return driver.ErrBadConn
	})
}

// AdvisoryLockKey 根据当前数据库 schema 与稳定任务名派生确定性的 int64 咨询锁键（FNV-1a 64-bit）。
// 绑定 current_schema() 确保多测试并行使用独立 PG schema 时互不阻塞。
func AdvisoryLockKey(schema, lockName string) int64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte("mfncanvas:worker:"))
	_, _ = hasher.Write([]byte(strings.TrimSpace(schema)))
	_, _ = hasher.Write([]byte(":"))
	_, _ = hasher.Write([]byte(strings.TrimSpace(lockName)))
	return int64(hasher.Sum64())
}

// TryWithAdvisoryLock 在独立独占数据库连接（*sql.Conn）上以 PostgreSQL 会话级非阻塞咨询锁
// （pg_try_advisory_lock）互斥执行 fn，适用于多实例部署下的周期扫描/统计/清理任务：
//   - 严禁跨连接池分别执行 lock 与 unlock；全程复用同一条物理连接并在 defer 中以
//     context.WithoutCancel(ctx) + 5s 超时执行 pg_advisory_unlock 后再归还连接，防止锁泄漏；
//   - 当其他实例已持有同锁时立即返回 (false, nil)，不阻塞当前 worker；
//   - 仅当成功获锁后执行 fn(ctx)，并透传 fn 的错误结果。
func TryWithAdvisoryLock(ctx context.Context, db *gorm.DB, lockName string, fn func(context.Context) error) (bool, error) {
	return tryWithAdvisoryLock(ctx, db, lockName, execAdvisoryUnlock, fn)
}

func execAdvisoryUnlock(ctx context.Context, conn *sql.Conn, key int64) error {
	_, err := conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, key)
	return err
}

func tryWithAdvisoryLock(
	ctx context.Context,
	db *gorm.DB,
	lockName string,
	unlockFn func(context.Context, *sql.Conn, int64) error,
	fn func(context.Context) error,
) (bool, error) {
	if db == nil {
		return false, errors.New("数据库连接无效")
	}
	lockName = strings.TrimSpace(lockName)
	if lockName == "" {
		return false, errors.New("咨询锁名称不能为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if unlockFn == nil {
		unlockFn = execAdvisoryUnlock
	}
	sqlDB, err := db.DB()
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
	key := AdvisoryLockKey(schema, lockName)

	var acquired bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&acquired); err != nil {
		return false, err
	}
	if !acquired {
		return false, nil
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), advisoryLockUnlockTimeout)
		defer cancel()
		if unlockErr := unlockFn(unlockCtx, conn, key); unlockErr != nil {
			slog.Warn("release postgres advisory lock failed, discarding physical connection", "lock", lockName, "schema", schema, "err", unlockErr)
			// 解锁失败或超时时严禁将仍持有会话级咨询锁的连接归还连接池，必须强制销毁物理连接。
			discardConn(conn)
		}
	}()
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if fn == nil {
		return true, nil
	}
	return true, fn(ctx)
}
