package model

// PaymentAnomaly 支付异常持久化表模型（如订单已关闭但渠道确认已支付），供管理端人工核实与登记处理结果。
type PaymentAnomaly struct {
	ID               string `gorm:"primaryKey;size:64"`
	ProviderID       string `gorm:"size:80;index"`
	ConfigID         string `gorm:"size:64"`
	OrderID          string `gorm:"size:64;uniqueIndex:idx_payment_anomaly_order_kind,priority:1"`
	Kind             string `gorm:"size:48;uniqueIndex:idx_payment_anomaly_order_kind,priority:2"`
	ProviderTradeNo  string `gorm:"size:96"`
	AmountFen        int64
	Currency         string `gorm:"size:8"`
	Status           string `gorm:"size:24;index"`
	Resolution       string `gorm:"size:32"`
	ResolutionNote   string `gorm:"size:1000"`
	ExternalRefundNo string `gorm:"size:128"`
	ResolvedBy       string `gorm:"size:64"`
	ResolvedAt       string `gorm:"size:64"`
	CreatedAt        string `gorm:"size:64;index"`
	UpdatedAt        string `gorm:"size:64"`
}
