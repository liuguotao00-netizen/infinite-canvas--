// Package repository 封装 bridge 模块 8 张持久化表的全部 GORM 数据访问（全链路透传 context.Context，零业务逻辑）。
package repository

import (
	"context"

	"gorm.io/gorm"

	"mfncanvas/internal/platform/kernel"
)

// Store 是 bridge 模块唯一的数据访问句柄。
type Store struct {
	db *gorm.DB
}

// NewStore 基于数据库连接句柄构造 bridge 仓储实例。
func NewStore(db *gorm.DB) *Store {
	return &Store{db: db}
}

// WithContext 返回绑定指定请求/任务上下文的浅拷贝 Store。
func (s *Store) WithContext(ctx context.Context) *Store {
	if s == nil || s.db == nil {
		return s
	}
	return &Store{db: s.db.WithContext(kernel.EnsureContext(ctx))}
}

// DB 返回底层数据库连接句柄，仅供咨询锁等平台基础设施使用。
func (s *Store) DB() *gorm.DB {
	if s == nil {
		return nil
	}
	return s.db
}

// Transaction 在绑定 ctx 的单个 PostgreSQL 事务内执行 fn，确保多表写入与 Outbox 严格原子提交。
func (s *Store) Transaction(ctx context.Context, fn func(tx *Store) error) error {
	scoped := s.WithContext(ctx)
	return scoped.db.Transaction(func(txDB *gorm.DB) error {
		return fn(&Store{db: txDB.WithContext(kernel.EnsureContext(ctx))})
	})
}
