package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"strings"
)

func ResolveConsumePool(capability string) billingdto.CreditPool {
	switch strings.ToLower(strings.TrimSpace(capability)) {
	case "image":
		return billingdto.CreditPoolImage
	case "video":
		return billingdto.CreditPoolVideo
	default:
		return billingdto.CreditPoolGeneral
	}
}

// AdminCreditAdjustResult 管理员调整用户算力池结果。
type AdminCreditAdjustResult struct {
	UserID             string                         `json:"userId"`
	Account            billingdto.CreditAccountPublic `json:"account"`
	Pool               billingdto.CreditPool          `json:"pool"`
	AmountMicrocredits int64                          `json:"amountMicrocredits"`
}
