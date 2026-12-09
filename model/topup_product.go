package model

import "time"

type TopupSaleStrategy string
type TopupProductKind string

const (
	TopupProductKindCredits    TopupProductKind = "credits"
	TopupProductKindStorage    TopupProductKind = "storage"
	TopupProductKindMembership TopupProductKind = "membership"
)

const (
	TopupSaleStrategyUnlimited TopupSaleStrategy = "unlimited"
	TopupSaleStrategyPeriodic  TopupSaleStrategy = "periodic"
	TopupSaleStrategyInventory TopupSaleStrategy = "inventory"
	TopupSaleStrategyTimed     TopupSaleStrategy = "timed"
)

type TopupProduct struct {
	ID                  string            `json:"id" gorm:"primaryKey;size:64"`
	Name                string            `json:"name" gorm:"size:120"`
	Description         string            `json:"description,omitempty" gorm:"size:500"`
	Kind                TopupProductKind  `json:"kind" gorm:"size:24;index"`
	AmountFen           int64             `json:"amountFen"`
	Currency            string            `json:"currency" gorm:"size:8"`
	CreditsMicrocredits int64             `json:"creditsMicrocredits"`
	StorageBytes        int64             `json:"storageBytes"`
	StorageDurationDays int               `json:"storageDurationDays"`
	MembershipGroup     string            `json:"membershipGroup" gorm:"size:40"`
	MembershipDays      int               `json:"membershipDays"`
	Enabled             bool              `json:"enabled" gorm:"index"`
	SortOrder           int               `json:"sortOrder"`
	SaleStrategy        TopupSaleStrategy `json:"saleStrategy" gorm:"size:24"`
	PeriodDays          int               `json:"periodDays,omitempty"`
	PeriodPurchaseLimit int               `json:"periodPurchaseLimit,omitempty"`
	StockTotal          int64             `json:"stockTotal,omitempty"`
	StockRemaining      int64             `json:"stockRemaining,omitempty"`
	SaleStartAt         *time.Time        `json:"saleStartAt,omitempty"`
	SaleEndAt           *time.Time        `json:"saleEndAt,omitempty"`
	SaleStatus          string            `json:"saleStatus,omitempty" gorm:"-"`
	CanPurchase         bool              `json:"canPurchase" gorm:"-"`
	CreatedAt           string            `json:"createdAt" gorm:"size:64"`
	UpdatedAt           string            `json:"updatedAt" gorm:"size:64"`
}

func (p TopupProduct) PayPriceCents() int {
	return int(p.AmountFen)
}
