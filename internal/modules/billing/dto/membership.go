package dto

const (
	MembershipTermWeek    = "week"
	MembershipTermMonth   = "month"
	MembershipTermQuarter = "quarter"
	MembershipTermYear    = "year"
)

// MembershipPeriod 会员权益时间段 DTO（叠加在基础 UserGroup 之上）。
type MembershipPeriod struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	GroupCode string `json:"groupCode"`
	StartsAt  string `json:"startsAt"`
	EndsAt    string `json:"endsAt"`
	Source    string `json:"source"` // payment | admin
	OrderID   string `json:"orderId"`
	CreatedAt string `json:"createdAt"`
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

func MembershipTermDays(term string) int {
	switch term {
	case MembershipTermWeek:
		return 7
	case MembershipTermMonth:
		return 30
	case MembershipTermQuarter:
		return 90
	case MembershipTermYear:
		return 365
	default:
		return 0
	}
}

func MembershipProductID(term string) string {
	return "membership-" + term
}

func DefaultMembershipCards() []MembershipCard {
	return []MembershipCard{
		{Term: MembershipTermWeek, Name: "周卡", DurationDays: 7, Currency: "CNY", Enabled: false},
		{Term: MembershipTermMonth, Name: "月卡", DurationDays: 30, Currency: "CNY", Enabled: false},
		{Term: MembershipTermQuarter, Name: "季卡", DurationDays: 90, Currency: "CNY", Enabled: false},
		{Term: MembershipTermYear, Name: "年卡", DurationDays: 365, Currency: "CNY", Enabled: false},
	}
}
