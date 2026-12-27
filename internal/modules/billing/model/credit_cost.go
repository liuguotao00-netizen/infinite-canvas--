package model

import pricevalue "mfncanvas/internal/shared/pricing"

// BillingCostSnapshot settle 时固化的成本快照（嵌入 BillingOrder 持久化模型）。
type BillingCostSnapshot struct {
	CostPricing            pricevalue.CreditCostPricing `json:"-" gorm:"embedded;embeddedPrefix:cost_"`
	CostBillingMode        string                       `json:"-" gorm:"size:32;not null;default:''"`
	CostQuantity           int64                        `json:"-" gorm:"not null;default:0"`
	CostAmountMicrocredits int64                        `json:"-" gorm:"not null;default:0"`
}
