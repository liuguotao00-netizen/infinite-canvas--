package service

import (
	"strings"

	"gorm.io/gorm"
	billingrepository "mfncanvas/internal/modules/billing/repository"
)

// HeldCreditsForAgentTurn 统计同一轮次预授权与实收占用的积分，供 Agent 授权决策读取剩余额度。
func HeldCreditsForAgentTurn(store *gorm.DB, userID, agentTurnID string) (int64, error) {
	if store == nil {
		return 0, nil
	}
	return billingrepository.NewStore(store).SumAgentTurnHeldMicrocredits(strings.TrimSpace(userID), strings.TrimSpace(agentTurnID))
}
