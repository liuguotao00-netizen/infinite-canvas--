package model

type PaymentOrderStatus string

const (
	PaymentOrderStatusPending PaymentOrderStatus = "pending"
	PaymentOrderStatusPaid    PaymentOrderStatus = "paid"
	PaymentOrderStatusClosed  PaymentOrderStatus = "closed"
	PaymentOrderStatusFailed  PaymentOrderStatus = "failed"
)

const (
	ProductKindCredits    = "credits"
	ProductKindStorage    = "storage"
	ProductKindMembership = "membership"
)

// PaymentOrder 充值支付订单（credits|storage|membership）。
type PaymentOrder struct {
	ID                       string             `json:"id" gorm:"primaryKey"`
	UserID                   string             `json:"userId" gorm:"index"`
	ProductID                string             `json:"productId" gorm:"index"`
	ProductName              string             `json:"productName" gorm:"size:191"`
	ProductKind              string             `json:"productKind" gorm:"size:32;index"` // credits|storage|membership
	Credits                  float64            `json:"credits" gorm:"type:decimal(20,2)"`
	CreditsMicrocredits      int64              `json:"creditsMicrocredits"`
	StorageBytes             int64              `json:"storageBytes"`
	StorageDurationDays      int                `json:"storageDurationDays"`
	MembershipDays           int                `json:"membershipDays"`
	MembershipGroup          string             `json:"membershipGroup" gorm:"size:40"`
	MembershipStartsAt       string             `json:"membershipStartsAt" gorm:"size:64"`
	MembershipEndsAt         string             `json:"membershipEndsAt" gorm:"size:64"`
	PayPriceCents            int                `json:"payPriceCents"`
	Currency                 string             `json:"currency" gorm:"size:16"`
	Status                   PaymentOrderStatus `json:"status" gorm:"size:32;index"`
	Channel                  string             `json:"channel" gorm:"size:32"`
	StockReserved            bool               `json:"-" gorm:"not null;default:false"`
	OutTradeNo               string             `json:"outTradeNo" gorm:"size:64;uniqueIndex"`
	TradeNo                  string             `json:"tradeNo" gorm:"size:64"`
	NotifyRaw                string             `json:"-" gorm:"type:text"`
	PaidAt                   string             `json:"paidAt" gorm:"size:64"`
	CreatedAt                string             `json:"createdAt" gorm:"size:64"`
	UpdatedAt                string             `json:"updatedAt" gorm:"size:64"`

	UserDisplayName string `json:"userDisplayName" gorm:"->;-:migration"`
}

type PaymentOrderList struct {
	Items []PaymentOrder `json:"items"`
	Total int            `json:"total"`
}