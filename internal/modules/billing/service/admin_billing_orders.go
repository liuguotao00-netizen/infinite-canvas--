package service

import (
	"encoding/json"
	billingdto "mfncanvas/internal/modules/billing/dto"
	"strings"
)

// AdminBillingOrderItem 管理端计费核对列表（对齐影策字段命名；展示「算力」在前端）。
type AdminBillingOrderItem struct {
	billingdto.BillingOrder
	Model                string                        `json:"model"`
	Error                string                        `json:"error,omitempty"`
	UserAccount          string                        `json:"userAccount,omitempty"`
	UserDisplayName      string                        `json:"userDisplayName,omitempty"`
	ImageUsage           *billingdto.ImageBillingUsage `json:"imageUsage,omitempty"`
	ImageMaxOutputImages int64                         `json:"imageMaxOutputImages,omitempty"`
	ReviewVersion        string                        `json:"reviewVersion,omitempty"`
	AllowedActions       []string                      `json:"allowedActions,omitempty"`
	BlockedReason        string                        `json:"blockedReason,omitempty"`
	TaskStatus           string                        `json:"taskStatus,omitempty"`
	TaskActive           bool                          `json:"taskActive,omitempty"`
	ProviderSubmitted    bool                          `json:"providerSubmitted,omitempty"`
	Delivered            bool                          `json:"delivered,omitempty"`
	EvidenceAvailable    bool                          `json:"evidenceAvailable,omitempty"`
	ReviewReason         string                        `json:"reviewReason,omitempty"`
	BillingUnit          string                        `json:"billingUnit,omitempty"`
}

func MarshalAdminBillingOrders(rows []billingdto.BillingOrder, usernames map[string]string) []AdminBillingOrderItem {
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
			var usage billingdto.ImageBillingUsage
			if json.Unmarshal([]byte(raw), &usage) == nil {
				item.ImageUsage = &usage
			}
		}
		out = append(out, item)
	}
	return out
}
