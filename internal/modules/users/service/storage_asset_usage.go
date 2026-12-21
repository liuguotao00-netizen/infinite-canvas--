package service

import (
	repo "mfncanvas/internal/modules/users/repository"

	"gorm.io/gorm"
)

// AssetStorageUsage 按个人用户统计占用；任一项查询失败都显式返回，禁止把失败当成 0。
func AssetStorageUsage(db *gorm.DB, userID string) (bytes, count int64, err error) {
	store := repo.NewStore(db)
	bytes, err = store.SumAssetPayloadBytes(userID)
	if err != nil {
		return 0, 0, err
	}
	count, err = store.CountAssets(userID)
	if err != nil {
		return 0, 0, err
	}
	return bytes, count, nil
}
