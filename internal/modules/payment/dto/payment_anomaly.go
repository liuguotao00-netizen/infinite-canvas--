package dto

const (
	PaymentAnomalyStatusOpen     = "open"
	PaymentAnomalyStatusResolved = "resolved"
	PaymentAnomalyStatusIgnored  = "ignored"

	PaymentAnomalyKindClosedOrderPaid        = "closed_order_paid"
	PaymentAnomalyKindMembershipGroupMissing = "membership_group_missing"

	PaymentAnomalyResolutionManualRefund = "manual_refund"
	PaymentAnomalyResolutionWaived       = "waived"
	PaymentAnomalyResolutionOther        = "other"
)

// PaymentAnomaly 支付异常记录（如订单已关闭但渠道确认已支付），供管理端人工核实与登记处理结果。
type PaymentAnomaly struct {
	ID               string `json:"id"`
	ProviderID       string `json:"providerId"`
	ConfigID         string `json:"configId,omitempty"`
	OrderID          string `json:"orderId"`
	Kind             string `json:"kind"`
	ProviderTradeNo  string `json:"providerTradeNo,omitempty"`
	AmountFen        int64  `json:"amountFen"`
	Currency         string `json:"currency"`
	Status           string `json:"status"`
	Resolution       string `json:"resolution,omitempty"`
	ResolutionNote   string `json:"resolutionNote,omitempty"`
	ExternalRefundNo string `json:"externalRefundNo,omitempty"`
	ResolvedBy       string `json:"resolvedBy,omitempty"`
	ResolvedAt       string `json:"resolvedAt,omitempty"`
	CreatedAt        string `json:"createdAt"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
}

type PaymentAnomalyList struct {
	Items    []PaymentAnomaly `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}
