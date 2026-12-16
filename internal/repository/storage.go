package repository

// SumStorageBytesByUser 配额用量：硬切后只汇总 resources。
func SumStorageBytesByUser(userID string) (int64, error) {
	return SumResourceBytesByUser(userID)
}
