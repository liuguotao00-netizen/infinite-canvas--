package model

type PaymentOrderStatus string

const (
	PaymentOrderStatusPending PaymentOrderStatus = "pending"
	PaymentOrderStatusPaid    PaymentOrderStatus = "paid"
	PaymentOrderStatusClosed  PaymentOrderStatus = "closed"
	PaymentOrderStatusFailed  PaymentOrderStatus = "failed"
)

// PaymentOrder 充值支付订单。
type PaymentOrder struct {
	ID                 string             `json:"id" gorm:"primaryKey"`
	UserID             string             `json:"userId" gorm:"index"`
	PackageID          string             `json:"packageId" gorm:"index"`
	PackageName        string             `json:"packageName" gorm:"size:191"`
	Credits            float64            `json:"credits" gorm:"type:decimal(20,2)"`
	BonusCredits       float64            `json:"bonusCredits" gorm:"type:decimal(20,2)"`
	OriginalPriceCents int                `json:"originalPriceCents"`
	PayPriceCents      int                `json:"payPriceCents"`
	ValidDays          int                `json:"validDays"`
	Status             PaymentOrderStatus `json:"status" gorm:"size:32;index"`
	Channel            string             `json:"channel" gorm:"size:32"`
	OutTradeNo         string             `json:"outTradeNo" gorm:"size:64;uniqueIndex"`
	TradeNo            string             `json:"tradeNo" gorm:"size:64"`
	NotifyRaw          string             `json:"-" gorm:"type:text"`
	PaidAt             string             `json:"paidAt" gorm:"size:64"`
	CreatedAt          string             `json:"createdAt" gorm:"size:64"`
	UpdatedAt          string             `json:"updatedAt" gorm:"size:64"`

	UserDisplayName string `json:"userDisplayName" gorm:"->;-:migration"`
}

type PaymentOrderList struct {
	Items []PaymentOrder `json:"items"`
	Total int            `json:"total"`
}