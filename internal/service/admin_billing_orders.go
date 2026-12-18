package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/model"
)

// AdminBillingOrderItem 管理端计费核对列表（对齐影策字段命名；展示「算力」在前端）。
type AdminBillingOrderItem struct {
	model.BillingOrder
	Model                string                   `json:"model"`
	Error                string                   `json:"error,omitempty"`
	UserAccount          string                   `json:"userAccount,omitempty"`
	UserDisplayName      string                   `json:"userDisplayName,omitempty"`
	ImageUsage           *model.ImageBillingUsage `json:"imageUsage,omitempty"`
	ImageMaxOutputImages int64                    `json:"imageMaxOutputImages,omitempty"`
}

func marshalAdminBillingOrders(rows []model.BillingOrder, usernames map[string]string) []AdminBillingOrderItem {
	out := make([]AdminBillingOrderItem, 0, len(rows))
	for _, order := range rows {
		account := usernames[order.UserID]
		if account == "" {
			account = usernames[strings.TrimSpace(order.UserID)]
		}
		item := AdminBillingOrderItem{
			BillingOrder:         order,
			Model:                strings.TrimSpace(order.ModelKey),
			Error:                strings.TrimSpace(order.ErrorText),
			UserAccount:          account,
			UserDisplayName:      account,
			ImageMaxOutputImages: order.ImageMaxOutputImages,
		}
		if raw := strings.TrimSpace(order.ImageUsageJSON); raw != "" {
			var usage model.ImageBillingUsage
			if json.Unmarshal([]byte(raw), &usage) == nil {
				item.ImageUsage = &usage
			}
		}
		out = append(out, item)
	}
	return out
}
