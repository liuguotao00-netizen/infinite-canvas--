package database

import (
	"context"
	"fmt"
	"io/fs"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Dialect 收口极少数真实存在跨数据库方言差异的底层能力。
// 当前仅注册唯一实现 postgres；未来扩展其他关系型数据库时只需新增实现并在 lookupDialect 注册，业务模块零改动。
type Dialect interface {
	Name() string
	GooseDialect() goose.Dialect
	EnsureDatabase(dsn string) error
	OpenDialector(dsn string) gorm.Dialector
	AdvisoryXactLock(tx *gorm.DB, namespace, key string) error
	AdvisoryXactLockKey(tx *gorm.DB, key int64) error
	SkipLockedClause() clause.Expression
	OctetLengthExpr(col string) string
	GooseSessionLocker(ctx context.Context, db *gorm.DB) (lock.SessionLocker, error)
	MigrationFS() (fs.FS, error)
}

// IsSupportedDriver 判断驱动名是否已注册为受支持的数据库方言（当前仅 postgres）。
func IsSupportedDriver(driver string) bool {
	_, err := lookupDialect(driver)
	return err == nil
}

func lookupDialect(driver string) (Dialect, error) {
	normalized := strings.ToLower(strings.TrimSpace(driver))
	if normalized == "" {
		normalized = "postgres"
	}
	switch normalized {
	case "postgres":
		return postgresDialect{}, nil
	default:
		return nil, fmt.Errorf("不支持的数据库驱动 %q（仅支持 postgres）", driver)
	}
}

func dialectForDB(db *gorm.DB) (Dialect, error) {
	if db == nil || db.Dialector == nil {
		return nil, fmt.Errorf("数据库连接无效")
	}
	return lookupDialect(db.Dialector.Name())
}

// AdvisoryXactLock 在当前事务内按 (namespace, key) 获取事务级咨询锁，事务提交/回滚时自动释放。
func AdvisoryXactLock(tx *gorm.DB, namespace, key string) error {
	d, err := dialectForDB(tx)
	if err != nil {
		return err
	}
	return d.AdvisoryXactLock(tx, namespace, key)
}

// AdvisoryXactLockKey 在当前事务内按固定 64 位整数键获取事务级咨询锁（供跨模块共享锁空间复用）。
func AdvisoryXactLockKey(tx *gorm.DB, key int64) error {
	d, err := dialectForDB(tx)
	if err != nil {
		return err
	}
	return d.AdvisoryXactLockKey(tx, key)
}

// SkipLockedClause 返回当前数据库方言的行级 FOR UPDATE SKIP LOCKED 锁子句。
func SkipLockedClause(db *gorm.DB) clause.Expression {
	d, err := dialectForDB(db)
	if err != nil {
		return clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}
	}
	return d.SkipLockedClause()
}
