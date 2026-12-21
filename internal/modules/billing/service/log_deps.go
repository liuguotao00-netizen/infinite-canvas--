package service

import (
	"gorm.io/gorm"

	billingrepository "mfncanvas/internal/modules/billing/repository"
)

// BillingOrderLogSnapshot 是日志模块展示账单状态所需的窄投影。
type BillingOrderLogSnapshot struct {
	UserID                     string
	ChannelID                  string
	Status                     string
	ReservedAmountMicrocredits int64
	ActualAmountMicrocredits   int64
}

// UpdateBillingOrderProviderRequestID 回写账单的上游请求 ID，由 billing 模块保证表归属。
func UpdateBillingOrderProviderRequestID(store *gorm.DB, orderID, providerRequestID string) error {
	return billingrepository.NewStore(store).UpdateBillingOrderProviderRequestID(orderID, providerRequestID)
}

// BillingOrderLogSnapshotsByIDs 批量读取账单日志展示快照。
func BillingOrderLogSnapshotsByIDs(store *gorm.DB, ids []string) (map[string]BillingOrderLogSnapshot, error) {
	orders, err := billingrepository.NewStore(store).BillingOrdersByIDs(ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]BillingOrderLogSnapshot, len(orders))
	for id, order := range orders {
		out[id] = BillingOrderLogSnapshot{
			UserID:                     order.UserID,
			ChannelID:                  order.ChannelID,
			Status:                     order.Status,
			ReservedAmountMicrocredits: order.ReservedAmountMicrocredits,
			ActualAmountMicrocredits:   order.ActualAmountMicrocredits,
		}
	}
	return out, nil
}
