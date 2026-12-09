package model

const (
	BillingStatusReserved = "reserved"
	BillingStatusRunning  = "running"
	BillingStatusSettled  = "settled"
	BillingStatusRefunded = "refunded"
	BillingStatusUncertain = "uncertain"
)

// BillingOrder 系统渠道 AI 预授权账单。
type BillingOrder struct {
	ID                           string `json:"id" gorm:"primaryKey;size:64"`
	UserID                       string `json:"userId" gorm:"index;size:64;not null"`
	IdempotencyKey               string `json:"idempotencyKey" gorm:"uniqueIndex;size:190;not null"`
	ModelKey                     string `json:"modelKey" gorm:"index;size:160"`
	Capability                   string `json:"capability" gorm:"size:32"`
	Pool                         string `json:"pool" gorm:"size:16"`
	BillingMode                  string `json:"billingMode" gorm:"size:32"`
	PriceCurrency                string `json:"priceCurrency" gorm:"size:16"`
	UnitPriceMicrocredits        int64  `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits  int64  `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits int64  `json:"outputTokenPriceMicrocredits"`
	MultiplierBasisPoints        int64  `json:"multiplierBasisPoints"`
	Quantity                     int64  `json:"quantity"`
	ReservedAmountMicrocredits   int64  `json:"reservedAmountMicrocredits"`
	ActualAmountMicrocredits     int64  `json:"actualAmountMicrocredits"`
	RefundedAmountMicrocredits   int64  `json:"refundedAmountMicrocredits"`
	AmountMicrocredits           int64  `json:"amountMicrocredits"` // 预估应付（与 reserved 对齐）
	Status                       string `json:"status" gorm:"size:24;index"`
	PoolReservationID            string `json:"poolReservationId" gorm:"size:64;index"`
	ProviderRequestID            string `json:"providerRequestId,omitempty" gorm:"size:190"`
	ImagePricingJSON             string `json:"-" gorm:"type:text"`
	ImageUsageJSON               string `json:"-" gorm:"type:text"`
	Note                         string `json:"note,omitempty" gorm:"size:500"`
	CreatedAt                    string `json:"createdAt" gorm:"size:64"`
	UpdatedAt                    string `json:"updatedAt" gorm:"size:64"`
	SettledAt                    string `json:"settledAt,omitempty" gorm:"size:64"`

	BillingCostSnapshot
}
