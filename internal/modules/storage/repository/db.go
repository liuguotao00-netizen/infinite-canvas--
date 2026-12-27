package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// Store 持有本域使用的数据库连接或调用方传入的事务。
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }
func (s *Store) DB() *gorm.DB     { return s.db }

// WithContext 返回绑定请求上下文的仓储副本，确保客户端断连或超时后及时取消在途 SQL。
func (s *Store) WithContext(ctx context.Context) *Store {
	if s == nil || s.db == nil || ctx == nil {
		return s
	}
	return NewStore(s.dbCtx(ctx))
}

func (s *Store) dbCtx(ctx context.Context) *gorm.DB {
	if s == nil || s.db == nil {
		return nil
	}
	if ctx == nil {
		return s.db
	}
	return s.db.WithContext(ctx)
}

func (store *Store) queryDB(tx *gorm.DB) (*gorm.DB, error) {
	if tx == nil {
		return nil, errors.New("数据库连接未初始化")
	}
	return tx, nil
}
