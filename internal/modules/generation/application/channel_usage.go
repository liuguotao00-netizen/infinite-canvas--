package application

import (
	"gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"
)

// ActiveChannelModelTasks 统计仍被排队/运行中任务引用的渠道模型数量（渠道删除前占用校验端口）。
func (svc Service) ActiveChannelModelTasks(tx *gorm.DB, ids []string) (int64, error) {
	return generationrepository.ActiveChannelModelTasks(tx, ids)
}

// ActiveLogicalModelTasks 统计仍被排队/运行中任务引用的逻辑模型数量（前台模型归档前占用校验端口）。
func (svc Service) ActiveLogicalModelTasks(tx *gorm.DB, id string) (int64, error) {
	return generationrepository.ActiveLogicalModelTasks(tx, id)
}
