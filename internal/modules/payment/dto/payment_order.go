package dto

type PaymentOrderStatus string

const (
	PaymentOrderStatusCreated      PaymentOrderStatus = "created"
	PaymentOrderStatusPending      PaymentOrderStatus = "pending"
	PaymentOrderStatusClosing      PaymentOrderStatus = "closing"
	PaymentOrderStatusClosed       PaymentOrderStatus = "closed"
	PaymentOrderStatusCredited     PaymentOrderStatus = "credited"
	PaymentOrderStatusCreateFailed PaymentOrderStatus = "create_failed"
	PaymentOrderStatusPaidAnomaly  PaymentOrderStatus = "paid_anomaly"
)

const (
	ProductKindCredits    = "credits"
	ProductKindStorage    = "storage"
	ProductKindMembership = "membership"
)

// PaymentOrder 充值支付订单（credits|storage|membership）。
type PaymentOrder struct {
	ID                    string             `json:"id"`
	UserID                string             `json:"userId"`
	IdempotencyKey        string             `json:"idempotencyKey"`
	ProductID             string             `json:"productId"`
	ProductName           string             `json:"productName"`
	ProductKind           string             `json:"productKind"`
	ProductSnapshotAt     string             `json:"productSnapshotAt"`
	CreditsMicrocredits   int64              `json:"creditsMicrocredits"`
	StorageBytes          int64              `json:"storageBytes"`
	StorageDurationDays   int                `json:"storageDurationDays"`
	MembershipDays        int                `json:"membershipDays"`
	MembershipGroup       string             `json:"membershipGroup"`
	MembershipStartsAt    string             `json:"membershipStartsAt"`
	MembershipEndsAt      string             `json:"membershipEndsAt"`
	AmountFen             int64              `json:"amountFen"`
	Currency              string             `json:"currency"`
	ChargeAmountFen       int64              `json:"chargeAmountFen"`
	ChargeCurrency        string             `json:"chargeCurrency"`
	ExchangeRateMicros    int64              `json:"exchangeRateMicros"`
	PaymentMethod         string             `json:"paymentMethod"`
	Status                PaymentOrderStatus `json:"status"`
	ProviderID            string             `json:"providerId"`
	PluginID              string             `json:"pluginId"`
	PluginVersion         string             `json:"pluginVersion"`
	ConfigVersion         string             `json:"configVersion"`
	ProviderConfigID      string             `json:"providerConfigId"`
	ProviderConfigVersion int64              `json:"providerConfigVersion"`
	CheckoutMode          string             `json:"checkoutMode,omitempty"`
	CheckoutValue         string             `json:"-"`
	CheckoutExpiresAt     string             `json:"checkoutExpiresAt,omitempty"`
	ExpiresAt             string             `json:"expiresAt"`
	StockReserved         bool               `json:"-"`
	MerchantOrderNo       string             `json:"merchantOrderNo"`
	ProviderTradeNo       string             `json:"providerTradeNo,omitempty"`
	ProviderStatus        string             `json:"providerStatus,omitempty"`
	NotifyRaw             string             `json:"-"`
	PaidAt                string             `json:"paidAt"`
	CreditedAt            string             `json:"creditedAt,omitempty"`
	ClosedAt              string             `json:"closedAt,omitempty"`
	LastQueriedAt         string             `json:"lastQueriedAt,omitempty"`
	LastError             string             `json:"lastError,omitempty"`
	CreatedAt             string             `json:"createdAt"`
	UpdatedAt             string             `json:"updatedAt"`

	UserDisplayName string `json:"userDisplayName"`
}

type PaymentOrderList struct {
	Items []PaymentOrder `json:"items"`
	Total int            `json:"total"`
}
