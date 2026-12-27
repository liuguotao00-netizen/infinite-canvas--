package repository

import (
	"context"

	"gorm.io/gorm"
)

type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }
func (store *Store) DB() *gorm.DB { return store.db }
func (store *Store) WithContext(ctx context.Context) *Store {
	if store == nil || store.db == nil || ctx == nil {
		return store
	}
	return &Store{db: store.db.WithContext(ctx)}
}
