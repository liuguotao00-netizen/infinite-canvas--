package dto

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

// TopupProduct 充值/存储/会员商品 DTO。
type TopupProduct struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Description         string            `json:"description,omitempty"`
	Kind                TopupProductKind  `json:"kind"`
	AmountFen           int64             `json:"amountFen"`
	Currency            string            `json:"currency"`
	CreditsMicrocredits int64             `json:"creditsMicrocredits"`
	StorageBytes        int64             `json:"storageBytes"`
	StorageDurationDays int               `json:"storageDurationDays"`
	MembershipGroup     string            `json:"membershipGroup"`
	MembershipDays      int               `json:"membershipDays"`
	Enabled             bool              `json:"enabled"`
	SortOrder           int               `json:"sortOrder"`
	SaleStrategy        TopupSaleStrategy `json:"saleStrategy"`
	PeriodDays          int               `json:"periodDays,omitempty"`
	PeriodPurchaseLimit int               `json:"periodPurchaseLimit,omitempty"`
	StockTotal          int64             `json:"stockTotal,omitempty"`
	StockRemaining      int64             `json:"stockRemaining,omitempty"`
	SaleStartAt         *time.Time        `json:"saleStartAt,omitempty"`
	SaleEndAt           *time.Time        `json:"saleEndAt,omitempty"`
	SaleStatus          string            `json:"saleStatus,omitempty"`
	CanPurchase         bool              `json:"canPurchase"`
	CreatedAt           string            `json:"createdAt"`
	UpdatedAt           string            `json:"updatedAt"`
}
