package repository

import (
	"context"

	"gorm.io/gorm"
)

// Store 持有本域使用的数据库连接或调用方传入的事务。
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }
func (s *Store) DB() *gorm.DB     { return s.db }
func (s *Store) WithContext(ctx context.Context) *Store {
	if s == nil || s.db == nil || ctx == nil {
		return s
	}
	return &Store{db: s.db.WithContext(ctx)}
}
