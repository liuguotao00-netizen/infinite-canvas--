package dto

const (
	PaymentAnomalyStatusOpen     = "open"
	PaymentAnomalyStatusResolved = "resolved"
	PaymentAnomalyStatusIgnored  = "ignored"

	PaymentAnomalyKindClosedOrderPaid = "closed_order_paid"

	PaymentAnomalyResolutionManualRefund = "manual_refund"
	PaymentAnomalyResolutionWaived       = "waived"
	PaymentAnomalyResolutionOther        = "other"
)

// PaymentAnomaly 支付异常记录（如订单已关闭但渠道确认已支付），供管理端人工核实与登记处理结果。
type PaymentAnomaly struct {
	ID               string `json:"id" gorm:"primaryKey;size:64"`
	ProviderID       string `json:"providerId" gorm:"size:80;index"`
	ConfigID         string `json:"configId,omitempty" gorm:"size:64"`
	OrderID          string `json:"orderId" gorm:"size:64;uniqueIndex:idx_payment_anomaly_order_kind,priority:1"`
	Kind             string `json:"kind" gorm:"size:48;uniqueIndex:idx_payment_anomaly_order_kind,priority:2"`
	ProviderTradeNo  string `json:"providerTradeNo,omitempty" gorm:"size:96"`
	AmountFen        int64  `json:"amountFen"`
	Currency         string `json:"currency" gorm:"size:8"`
	Status           string `json:"status" gorm:"size:24;index"`
	Resolution       string `json:"resolution,omitempty" gorm:"size:32"`
	ResolutionNote   string `json:"resolutionNote,omitempty" gorm:"size:1000"`
	ExternalRefundNo string `json:"externalRefundNo,omitempty" gorm:"size:128"`
	ResolvedBy       string `json:"resolvedBy,omitempty" gorm:"size:64"`
	ResolvedAt       string `json:"resolvedAt,omitempty" gorm:"size:64"`
	CreatedAt        string `json:"createdAt" gorm:"size:64;index"`
	UpdatedAt        string `json:"updatedAt,omitempty" gorm:"size:64"`
}

type PaymentAnomalyList struct {
	Items    []PaymentAnomaly `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}
