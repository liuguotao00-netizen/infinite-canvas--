package model

// RiskEvent 风控事件持久化表模型，记录短信发送被拒绝、配额超限、黑名单命中等情况。
type RiskEvent struct {
	ID          string `gorm:"primaryKey"`
	Type        string `gorm:"size:64;index"`
	PhoneMasked string `gorm:"size:32"`
	IP          string `gorm:"size:64;index"`
	DeviceID    string `gorm:"size:128"`
	Scene       string `gorm:"size:32"`
	Detail      string `gorm:"size:512"`
	CreatedAt   string `gorm:"size:64;index"`
}
