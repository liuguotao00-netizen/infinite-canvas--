package model

import paymentdto "mfncanvas/internal/modules/payment/dto"

// PaymentOrder 充值支付订单持久化表模型（credits|storage|membership）。
type PaymentOrder struct {
	ID                    string `gorm:"primaryKey"`
	UserID                string `gorm:"uniqueIndex:idx_payment_user_idempotency,priority:1;index:idx_payment_orders_user_created,priority:1"`
	IdempotencyKey        string `gorm:"size:120;uniqueIndex:idx_payment_user_idempotency,priority:2"`
	ProductID             string `gorm:"index"`
	ProductName           string `gorm:"size:191"`
	ProductKind           string `gorm:"size:32;index"`
	ProductSnapshotAt     string `gorm:"size:64"`
	CreditsMicrocredits   int64
	StorageBytes          int64
	StorageDurationDays   int
	MembershipDays        int
	MembershipGroup       string `gorm:"size:40"`
	MembershipStartsAt    string `gorm:"size:64"`
	MembershipEndsAt      string `gorm:"size:64"`
	AmountFen             int64
	Currency              string `gorm:"size:16"`
	ChargeAmountFen       int64
	ChargeCurrency        string `gorm:"size:8"`
	ExchangeRateMicros    int64
	PaymentMethod         string                        `gorm:"size:40"`
	Status                paymentdto.PaymentOrderStatus `gorm:"size:32;index:idx_payment_orders_status_expires,priority:1"`
	ProviderID            string                        `gorm:"size:80;index"`
	PluginID              string                        `gorm:"size:120"`
	PluginVersion         string                        `gorm:"size:40"`
	ConfigVersion         string                        `gorm:"size:64"`
	ProviderConfigID      string                        `gorm:"size:64;index"`
	ProviderConfigVersion int64
	CheckoutMode          string `gorm:"size:24"`
	CheckoutValue         string `gorm:"type:text"`
	CheckoutExpiresAt     string `gorm:"size:64"`
	ExpiresAt             string `gorm:"size:64;index;index:idx_payment_orders_status_expires,priority:2"`
	StockReserved         bool   `gorm:"not null;default:false"`
	MerchantOrderNo       string `gorm:"size:64;uniqueIndex"`
	ProviderTradeNo       string `gorm:"size:96;uniqueIndex:ux_payment_provider_trade_no,where:provider_trade_no <> ''"`
	ProviderStatus        string `gorm:"size:40"`
	NotifyRaw             string `gorm:"type:text"`
	PaidAt                string `gorm:"size:64"`
	CreditedAt            string `gorm:"size:64"`
	ClosedAt              string `gorm:"size:64"`
	LastQueriedAt         string `gorm:"size:64"`
	LastError             string `gorm:"size:1000"`
	CreatedAt             string `gorm:"size:64;index:idx_payment_orders_user_created,priority:2"`
	UpdatedAt             string `gorm:"size:64"`

	UserDisplayName string `gorm:"->;-:migration"`
}
