package model

// UserSession 登录会话持久化表模型（纯模块内部表），用于 Access Token 吊销、Refresh Token 轮换与设备管理。
type UserSession struct {
	ID               string `gorm:"primaryKey"`
	UserID           string `gorm:"index"`
	JTI              string `gorm:"size:64;index"`
	RefreshTokenHash string `gorm:"size:64;index"`
	DeviceID         string `gorm:"size:128;index"`
	DeviceName       string `gorm:"size:191"`
	IP               string `gorm:"size:64"`
	UserAgent        string `gorm:"size:512"`
	CreatedAt        string `gorm:"size:64"`
	LastSeenAt       string `gorm:"size:64"`
	ExpiresAt        string `gorm:"size:64"`
	RevokedAt        string `gorm:"size:64"`
	// PreviousRefreshHash/RotatedAt 记录上一代 refresh token 与轮换时间，用于并发刷新宽限窗内的幂等判定；窗外重放视为盗用。
	PreviousRefreshHash string `gorm:"size:64;index"`
	RotatedAt           string `gorm:"size:64"`
}
