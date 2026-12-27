package repository

import (
	"context"

	"gorm.io/gorm"
)

// Store 只绑定调用者提供的连接或事务，不持有连接生命周期。
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }
func (store *Store) DB() *gorm.DB { return store.db }

// WithContext 返回绑定请求上下文的仓储副本，确保客户端断连或超时后及时取消在途 SQL。
func (store *Store) WithContext(ctx context.Context) *Store {
	if store == nil || store.db == nil || ctx == nil {
		return store
	}
	return NewStore(store.dbCtx(ctx))
}

func (store *Store) dbCtx(ctx context.Context) *gorm.DB {
	if store == nil || store.db == nil {
		return nil
	}
	if ctx == nil {
		return store.db
	}
	return store.db.WithContext(ctx)
}
