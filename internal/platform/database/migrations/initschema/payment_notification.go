package initschema

// PaymentNotification 验签后的支付回调收件箱；履约由 worker 异步完成。
type PaymentNotification struct {
	ID               string `json:"id" gorm:"primaryKey;size:64"`
	ProviderID       string `json:"providerId" gorm:"size:80;uniqueIndex:idx_payment_provider_event,priority:1"`
	ProviderEventID  string `json:"providerEventId" gorm:"size:160;uniqueIndex:idx_payment_provider_event,priority:2"`
	ProviderConfigID string `json:"providerConfigId" gorm:"size:64;index"`
	MerchantOrderNo  string `json:"merchantOrderNo" gorm:"size:64;index"`
	PaymentOrderID   string `json:"paymentOrderId" gorm:"size:64;index"`
	PayloadDigest    string `json:"payloadDigest" gorm:"size:64"`
	PayloadCipher    string `json:"-" gorm:"type:text"`
	NormalizedJSON   string `json:"-" gorm:"type:text"`
	Status           string `json:"status" gorm:"size:24;index"` // pending|processed|failed
	Attempts         int    `json:"attempts"`
	LastError        string `json:"lastError,omitempty" gorm:"size:1000"`
	NextAttemptAt    string `json:"nextAttemptAt" gorm:"size:64;index"`
	ProcessedAt      string `json:"processedAt,omitempty" gorm:"size:64"`
	CreatedAt        string `json:"createdAt" gorm:"size:64;index"`
	UpdatedAt        string `json:"updatedAt" gorm:"size:64"`
}

const (
	PaymentNotificationPending   = "pending"
	PaymentNotificationProcessed = "processed"
	PaymentNotificationFailed    = "failed"
)
