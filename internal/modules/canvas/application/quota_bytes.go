package application

import (
	"gorm.io/gorm"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"
)

// QuotaBytes 返回用户画布项目结构化数据占用，供 users 仓储配额校验注入使用。
func QuotaBytes(store, tx *gorm.DB, userID string) (int64, error) {
	return canvasrepository.NewStore(store).SumCanvasProjectDataBytesTx(tx, userID)
}
