package billing

import (
	time "time"
)

type MembershipStatusView struct {
	SalesEnabled        bool               `json:"salesEnabled"`
	StorageSalesEnabled bool               `json:"storageSalesEnabled"`
	BaseGroup           string             `json:"baseGroup"`
	EffectiveGroup      string             `json:"effectiveGroup"`
	EndsAt              string             `json:"endsAt"`
	Periods             []MembershipPeriod `json:"periods"`
	Cards               []MembershipCard   `json:"cards"`
	AllCards            []MembershipCard   `json:"allCards"`
}

type MembershipPeriod struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	GroupCode string `json:"groupCode"`
	StartsAt  string `json:"startsAt"`
	EndsAt    string `json:"endsAt"`
	Source    string `json:"source"`
	OrderID   string `json:"orderId"`
	CreatedAt string `json:"createdAt"`
}

type MembershipCard struct {
	Term                string `json:"term"`
	Enabled             bool   `json:"enabled"`
	Currency            string `json:"currency"`
	AmountFen           int    `json:"amountFen"`
	MembershipGroup     string `json:"membershipGroup"`
	CreditsMicrocredits int64  `json:"creditsMicrocredits"`
	DurationDays        int    `json:"durationDays"`
	Name                string `json:"name"`
}

type MembershipSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}

type StorageSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}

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

type TopupProductKind string

type TopupSaleStrategy string
