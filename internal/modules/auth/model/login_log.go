package model

// LoginLog 登录日志持久化表模型，成功与失败都记录。
type LoginLog struct {
	ID        string `gorm:"primaryKey"`
	UserID    string `gorm:"size:64;index"`
	Username  string `gorm:"size:64"`
	Method    string `gorm:"size:32;index"`
	Result    string `gorm:"size:32;index"`
	Reason    string `gorm:"size:191"`
	IP        string `gorm:"size:64;index"`
	UserAgent string `gorm:"size:512"`
	CreatedAt string `gorm:"size:64;index"`
}
