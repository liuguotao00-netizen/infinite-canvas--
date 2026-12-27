package application

import (
	"gorm.io/gorm"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"
)

// QuotaBytes 返回用户画布项目与画布媒体版本表的结构化数据总占用，供 users 仓储配额校验注入使用。
func QuotaBytes(tx *gorm.DB, userID string) (int64, error) {
	repo := canvasrepository.NewStore(tx)
	projectBytes, err := repo.SumCanvasProjectDataBytesTx(tx, userID)
	if err != nil {
		return 0, err
	}
	versionBytes, err := repo.SumCanvasMediaVersionBytesTx(tx, userID)
	if err != nil {
		return 0, err
	}
	return projectBytes + versionBytes, nil
}
