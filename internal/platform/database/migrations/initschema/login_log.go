package initschema

// LoginLog 登录日志，成功与失败都记录。
type LoginLog struct {
	ID        string `json:"id" gorm:"primaryKey"`
	UserID    string `json:"userId" gorm:"size:64;index"`
	Username  string `json:"username" gorm:"size:64"`
	Method    string `json:"method" gorm:"size:32;index"`
	Result    string `json:"result" gorm:"size:32;index"`
	Reason    string `json:"reason" gorm:"size:191"`
	IP        string `json:"ip" gorm:"size:64;index"`
	UserAgent string `json:"userAgent" gorm:"size:512"`
	CreatedAt string `json:"createdAt" gorm:"size:64;index"`
}

// LoginLogList 登录日志分页结果。
type LoginLogList struct {
	Items []LoginLog `json:"items"`
	Total int        `json:"total"`
}
