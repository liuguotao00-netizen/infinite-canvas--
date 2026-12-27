package repository

import (
	"strings"

	billingmodel "mfncanvas/internal/modules/billing/model"
)

// SumAgentTurnHeldMicrocredits 统计同一用户同一 Agent 轮次已占用（预授权/实收扣除已退款）的积分。
func (store *Store) SumAgentTurnHeldMicrocredits(userID, agentTurnID string) (int64, error) {
	userID = strings.TrimSpace(userID)
	agentTurnID = strings.TrimSpace(agentTurnID)
	if userID == "" || agentTurnID == "" {
		return 0, nil
	}
	var orders []struct {
		Status   string
		Reserved int64
		Actual   int64
		Refunded int64
	}
	err := store.DB().Model(&billingmodel.BillingOrder{}).
		Select("status, reserved_amount_microcredits AS reserved, actual_amount_microcredits AS actual, refunded_amount_microcredits AS refunded").
		Where("user_id = ? AND agent_turn_id = ?", userID, agentTurnID).
		Find(&orders).Error
	if err != nil {
		return 0, err
	}
	var total int64
	for _, order := range orders {
		held := order.Reserved
		if order.Actual > held {
			held = order.Actual
		}
		held -= order.Refunded
		if held > 0 {
			total += held
		}
	}
	return total, nil
}
