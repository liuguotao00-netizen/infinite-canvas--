package dto

import pricevalue "mfncanvas/internal/shared/pricing"

// BillingCostSnapshot settle 时固化的成本快照 DTO。
type BillingCostSnapshot struct {
	CostPricing            pricevalue.CreditCostPricing `json:"-"`
	CostBillingMode        string                       `json:"-"`
	CostQuantity           int64                        `json:"-"`
	CostAmountMicrocredits int64                        `json:"-"`
}
