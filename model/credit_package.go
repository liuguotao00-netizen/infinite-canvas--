package model

// CreditPackage 算力充值套餐。
type CreditPackage struct {
	ID                 string  `json:"id" gorm:"primaryKey"`
	Name               string  `json:"name" gorm:"size:191"`
	Credits            float64 `json:"credits" gorm:"type:decimal(20,2)"`
	BonusCredits       float64 `json:"bonusCredits" gorm:"type:decimal(20,2)"`
	OriginalPriceCents int     `json:"originalPriceCents"`
	PayPriceCents      int     `json:"payPriceCents"`
	MarketingText      string  `json:"marketingText" gorm:"type:text"`
	BadgeText          string  `json:"badgeText" gorm:"size:64"`
	ValidDays          int     `json:"validDays"`
	SortOrder          int     `json:"sortOrder"`
	Enabled            bool    `json:"enabled"`
	CreatedAt          string  `json:"createdAt" gorm:"size:64"`
	UpdatedAt          string  `json:"updatedAt" gorm:"size:64"`
}

type CreditPackageList struct {
	Items []CreditPackage `json:"items"`
	Total int             `json:"total"`
}