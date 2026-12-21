package initschema

const (
	MembershipTermWeek    = "week"
	MembershipTermMonth   = "month"
	MembershipTermQuarter = "quarter"
	MembershipTermYear    = "year"
)

// MembershipPeriod 会员权益时间段（叠加在基础 UserGroup 之上）。
type MembershipPeriod struct {
	ID        string `json:"id" gorm:"primaryKey"`
	UserID    string `json:"userId" gorm:"index:idx_membership_user_end,priority:1;size:64"`
	GroupCode string `json:"groupCode" gorm:"size:40"`
	StartsAt  string `json:"startsAt" gorm:"size:64"`
	EndsAt    string `json:"endsAt" gorm:"size:64;index:idx_membership_user_end,priority:2"`
	Source    string `json:"source" gorm:"size:32"` // payment | admin
	OrderID   string `json:"orderId" gorm:"size:64;index"`
	CreatedAt string `json:"createdAt" gorm:"size:64"`
}

// MembershipCard 固定四卡之一（week/month/quarter/year）。
type MembershipCard struct {
	Term                string `json:"term"` // week|month|quarter|year
	Enabled             bool   `json:"enabled"`
	Currency            string `json:"currency"` // CNY|USD|credits
	AmountFen           int    `json:"amountFen"`
	MembershipGroup     string `json:"membershipGroup"`
	CreditsMicrocredits int64  `json:"creditsMicrocredits"`
	DurationDays        int    `json:"durationDays"`
	Name                string `json:"name"`
}

// MembershipSalesSetting 会员销售总开关。四卡存在 TopupProduct（id=membership-{term}）。
type MembershipSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}

// StorageSalesSetting 存储扩容销售总开关。
type StorageSalesSetting struct {
	SalesEnabled bool `json:"salesEnabled"`
}
