package dto

// LoginLog 登录日志，成功与失败都记录。
type LoginLog struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	Method    string `json:"method"`
	Result    string `json:"result"`
	Reason    string `json:"reason"`
	IP        string `json:"ip"`
	UserAgent string `json:"userAgent"`
	CreatedAt string `json:"createdAt"`
}
