package initschema

// UserSession 登录会话，用于 Access Token 吊销、Refresh Token 轮换与设备管理。
type UserSession struct {
	ID               string `json:"id" gorm:"primaryKey"`
	UserID           string `json:"userId" gorm:"index"`
	JTI              string `json:"jti" gorm:"size:64;index"`
	RefreshTokenHash string `json:"-" gorm:"size:64;index"`
	DeviceID         string `json:"deviceId" gorm:"size:128;index"`
	DeviceName       string `json:"deviceName" gorm:"size:191"`
	IP               string `json:"ip" gorm:"size:64"`
	UserAgent        string `json:"userAgent" gorm:"size:512"`
	CreatedAt        string `json:"createdAt" gorm:"size:64"`
	LastSeenAt       string `json:"lastSeenAt" gorm:"size:64"`
	ExpiresAt        string `json:"expiresAt" gorm:"size:64"`
	RevokedAt        string `json:"revokedAt" gorm:"size:64"`
}

// SessionView 设备管理页面展示的会话信息。
type SessionView struct {
	ID         string `json:"id"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	IP         string `json:"ip"`
	CreatedAt  string `json:"createdAt"`
	LastSeenAt string `json:"lastSeenAt"`
	ExpiresAt  string `json:"expiresAt"`
	Current    bool   `json:"current"`
}
