package repository

// SumStorageBytesByUser 配额用量：硬切后只汇总 resources。
func (store *Store) SumStorageBytesByUser(userID string) (int64, error) {
	return store.SumResourceBytesByUser(userID)
}
