package model

// MembershipPeriod 会员权益时间段持久化表模型（表 membership_periods）。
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
