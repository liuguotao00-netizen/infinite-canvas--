package repository

import "gorm.io/gorm"

// Store 持有本域使用的数据库连接或调用方传入的事务。
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }
func (s *Store) DB() *gorm.DB     { return s.db }

func (store *Store) queryDB(tx *gorm.DB) (*gorm.DB, error) {
	if tx != nil {
		return tx, nil
	}
	return store.DB(), nil
}
