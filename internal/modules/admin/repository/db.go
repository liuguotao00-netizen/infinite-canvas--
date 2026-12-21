package repository

import "gorm.io/gorm"

// Store 只绑定调用者提供的连接或事务，不持有连接生命周期。
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }
func (store *Store) DB() *gorm.DB { return store.db }
