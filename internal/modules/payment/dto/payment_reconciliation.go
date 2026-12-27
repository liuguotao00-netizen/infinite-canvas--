package dto

// PaymentReconciliationRun 对账批次契约（查单补履约或日账单）。
type PaymentReconciliationRun struct {
	ID             string `json:"id"`
	ProviderID     string `json:"providerId"`
	ConfigID       string `json:"configId"`
	BillDate       string `json:"billDate"`
	Kind           string `json:"kind"` // trade_bill
	Status         string `json:"status"`
	Scanned        int    `json:"scanned"`
	Paid           int    `json:"paid"`
	Closed         int    `json:"closed"`
	Failed         int    `json:"failed"`
	MatchItems     int    `json:"matchItems"`
	RecoveredItems int    `json:"recoveredItems"`
	Error          string `json:"error,omitempty"`
	StartedAt      string `json:"startedAt"`
	CompletedAt    string `json:"completedAt,omitempty"`
	CreatedAt      string `json:"createdAt"`
}

// PaymentReconciliationItem 对账明细行契约。
type PaymentReconciliationItem struct {
	ID              string `json:"id"`
	RunID           string `json:"runId"`
	PaymentOrderID  string `json:"paymentOrderId"`
	MerchantOrderNo string `json:"merchantOrderNo"`
	ProviderID      string `json:"providerId"`
	ProviderTradeNo string `json:"providerTradeNo"`
	AmountFen       int64  `json:"amountFen"`
	Currency        string `json:"currency"`
	Result          string `json:"result"`
	Detail          string `json:"detail,omitempty"`
	CreatedAt       string `json:"createdAt"`
}
