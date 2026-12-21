package service

// PaymentAnomalyQuery 管理端支付异常列表筛选与分页参数。
type PaymentAnomalyQuery struct {
	Status     string
	ProviderID string
	OrderID    string
	From       string
	To         string
	Page       int
	PageSize   int
}

// ResolvePaymentAnomalyRequest 人工处理支付异常请求。
type ResolvePaymentAnomalyRequest struct {
	Status           string `json:"status"`
	Resolution       string `json:"resolution"`
	ResolutionNote   string `json:"resolutionNote"`
	ExternalRefundNo string `json:"externalRefundNo,omitempty"`
}
