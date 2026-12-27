package model

// PaymentReconciliationRun 对账批次持久化表模型（查单补履约或日账单）。
type PaymentReconciliationRun struct {
	ID             string `gorm:"primaryKey;size:64"`
	ProviderID     string `gorm:"size:80;index;uniqueIndex:idx_payment_reconciliation_running_unique,priority:1,where:status = 'running'"`
	ConfigID       string `gorm:"size:64;index"`
	BillDate       string `gorm:"size:10;index;uniqueIndex:idx_payment_reconciliation_running_unique,priority:2,where:status = 'running'"`
	Kind           string `gorm:"size:24;index"` // trade_bill
	Status         string `gorm:"size:24;index"`
	Scanned        int
	Paid           int
	Closed         int
	Failed         int
	MatchItems     int
	RecoveredItems int
	Error          string `gorm:"size:1000"`
	StartedAt      string `gorm:"size:64"`
	CompletedAt    string `gorm:"size:64"`
	CreatedAt      string `gorm:"size:64;index"`
}

// PaymentReconciliationItem 对账明细行持久化表模型。
type PaymentReconciliationItem struct {
	ID              string `gorm:"primaryKey;size:64"`
	RunID           string `gorm:"size:64;index"`
	PaymentOrderID  string `gorm:"size:64;index"`
	MerchantOrderNo string `gorm:"size:64;index"`
	ProviderID      string `gorm:"size:80"`
	ProviderTradeNo string `gorm:"size:128;not null;default:''"`
	AmountFen       int64  `gorm:"not null;default:0"`
	Currency        string `gorm:"size:16;not null;default:''"`
	Result          string `gorm:"size:48;index"`
	Detail          string `gorm:"size:1000"`
	CreatedAt       string `gorm:"size:64"`
}
