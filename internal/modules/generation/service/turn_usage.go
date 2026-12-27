package service

import (
	"gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"
)

// TurnMediaUsage 读取同一轮次已创建的媒体生成任务数与规范视频秒数，供 Agent 层预算与审批展示复用。
func TurnMediaUsage(store *gorm.DB, userID, agentTurnID string) (int, int, error) {
	return generationrepository.NewStore(store).TurnMediaUsage(userID, agentTurnID)
}
