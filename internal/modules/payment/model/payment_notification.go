package model

// PaymentNotification 验签后的支付回调收件箱持久化表模型（纯模块内部表）；履约由 worker 异步完成。
type PaymentNotification struct {
	ID               string `gorm:"primaryKey;size:64"`
	ProviderID       string `gorm:"size:80;uniqueIndex:idx_payment_provider_event,priority:1"`
	ProviderEventID  string `gorm:"size:160;uniqueIndex:idx_payment_provider_event,priority:2"`
	ProviderConfigID string `gorm:"size:64;index"`
	MerchantOrderNo  string `gorm:"size:64;index"`
	PaymentOrderID   string `gorm:"size:64;index"`
	PayloadDigest    string `gorm:"size:64"`
	PayloadCipher    string `gorm:"type:text"`
	NormalizedJSON   string `gorm:"type:text"`
	Status           string `gorm:"size:24;index"` // pending|processed|failed
	Attempts         int
	LastError        string `gorm:"size:1000"`
	NextAttemptAt    string `gorm:"size:64;index"`
	ProcessedAt      string `gorm:"size:64"`
	CreatedAt        string `gorm:"size:64;index"`
	UpdatedAt        string `gorm:"size:64"`
}

const (
	PaymentNotificationPending   = "pending"
	PaymentNotificationProcessed = "processed"
	PaymentNotificationFailed    = "failed"
)
