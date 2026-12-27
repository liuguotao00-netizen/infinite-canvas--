package service

import (
	repo "mfncanvas/internal/modules/canvas/repository"

	"gorm.io/gorm"
)

// CanvasStorageUsage 按个人用户统计占用（含画布正文与画布媒体版本表）；任一项查询失败都显式返回，禁止把失败当成 0。
func CanvasStorageUsage(db *gorm.DB, userID string) (bytes, count int64, err error) {
	store := repo.NewStore(db)
	projectBytes, err := store.SumCanvasProjectDataBytes(userID)
	if err != nil {
		return 0, 0, err
	}
	versionBytes, err := store.SumCanvasMediaVersionBytesTx(db, userID)
	if err != nil {
		return 0, 0, err
	}
	count, err = store.CountCanvasProjects(userID)
	if err != nil {
		return 0, 0, err
	}
	return projectBytes + versionBytes, count, nil
}
