package model

type PaymentOrderStatus string

const (
	PaymentOrderStatusCreated      PaymentOrderStatus = "created"
	PaymentOrderStatusPending      PaymentOrderStatus = "pending"
	PaymentOrderStatusClosing      PaymentOrderStatus = "closing"
	PaymentOrderStatusClosed       PaymentOrderStatus = "closed"
	PaymentOrderStatusCredited     PaymentOrderStatus = "credited"
	PaymentOrderStatusCreateFailed PaymentOrderStatus = "create_failed"
)

const (
	ProductKindCredits    = "credits"
	ProductKindStorage    = "storage"
	ProductKindMembership = "membership"
)

// PaymentOrder 充值支付订单（credits|storage|membership）。
type PaymentOrder struct {
	ID                    string             `json:"id" gorm:"primaryKey"`
	UserID                string             `json:"userId" gorm:"index;uniqueIndex:idx_payment_user_idempotency,priority:1"`
	IdempotencyKey        string             `json:"idempotencyKey" gorm:"size:120;uniqueIndex:idx_payment_user_idempotency,priority:2"`
	ProductID             string             `json:"productId" gorm:"index"`
	ProductName           string             `json:"productName" gorm:"size:191"`
	ProductKind           string             `json:"productKind" gorm:"size:32;index"`
	ProductSnapshotAt     string             `json:"productSnapshotAt" gorm:"size:64"`
	Credits               float64            `json:"credits" gorm:"type:decimal(20,2)"`
	CreditsMicrocredits   int64              `json:"creditsMicrocredits"`
	StorageBytes          int64              `json:"storageBytes"`
	StorageDurationDays   int                `json:"storageDurationDays"`
	MembershipDays        int                `json:"membershipDays"`
	MembershipGroup       string             `json:"membershipGroup" gorm:"size:40"`
	MembershipStartsAt    string             `json:"membershipStartsAt" gorm:"size:64"`
	MembershipEndsAt      string             `json:"membershipEndsAt" gorm:"size:64"`
	AmountFen             int64              `json:"amountFen"`
	Currency              string             `json:"currency" gorm:"size:16"`
	ChargeAmountFen       int64              `json:"chargeAmountFen"`
	ChargeCurrency        string             `json:"chargeCurrency" gorm:"size:8"`
	ExchangeRateMicros    int64              `json:"exchangeRateMicros"`
	PaymentMethod         string             `json:"paymentMethod" gorm:"size:40"`
	Status                PaymentOrderStatus `json:"status" gorm:"size:32;index"`
	ProviderID            string             `json:"providerId" gorm:"size:80;index"`
	PluginID              string             `json:"pluginId" gorm:"size:120"`
	PluginVersion         string             `json:"pluginVersion" gorm:"size:40"`
	ConfigVersion         string             `json:"configVersion" gorm:"size:64"`
	ProviderConfigID      string             `json:"providerConfigId" gorm:"size:64;index"`
	ProviderConfigVersion int64              `json:"providerConfigVersion"`
	CheckoutMode          string             `json:"checkoutMode,omitempty" gorm:"size:24"`
	CheckoutValue         string             `json:"-" gorm:"type:text"`
	CheckoutExpiresAt     string             `json:"checkoutExpiresAt,omitempty" gorm:"size:64"`
	ExpiresAt             string             `json:"expiresAt" gorm:"size:64;index"`
	StockReserved         bool               `json:"-" gorm:"not null;default:false"`
	MerchantOrderNo       string             `json:"merchantOrderNo" gorm:"size:64;uniqueIndex"`
	ProviderTradeNo       string             `json:"providerTradeNo,omitempty" gorm:"size:96"`
	ProviderStatus        string             `json:"providerStatus,omitempty" gorm:"size:40"`
	NotifyRaw             string             `json:"-" gorm:"type:text"`
	PaidAt                string             `json:"paidAt" gorm:"size:64"`
	CreditedAt            string             `json:"creditedAt,omitempty" gorm:"size:64"`
	ClosedAt              string             `json:"closedAt,omitempty" gorm:"size:64"`
	LastQueriedAt         string             `json:"lastQueriedAt,omitempty" gorm:"size:64"`
	LastError             string             `json:"lastError,omitempty" gorm:"size:1000"`
	CreatedAt             string             `json:"createdAt" gorm:"size:64"`
	UpdatedAt             string             `json:"updatedAt" gorm:"size:64"`

	UserDisplayName string `json:"userDisplayName" gorm:"->;-:migration"`
}

type PaymentOrderList struct {
	Items []PaymentOrder `json:"items"`
	Total int            `json:"total"`
}
