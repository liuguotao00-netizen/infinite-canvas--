package dto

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
