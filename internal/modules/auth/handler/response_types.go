// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package auth

// 认证接口本地响应 DTO。
type captchaResponse struct {
	ID        string `json:"id"`
	Image     string `json:"image"`
	ExpiresIn int    `json:"expiresIn"`
}

type smsTicketResponse struct {
	SmsTicket        string `json:"smsTicket"`
	ExpiresInSeconds int    `json:"expiresInSeconds"`
}

type smsSendResponse struct {
	RequestID         string `json:"requestId"`
	RetryAfterSeconds int    `json:"retryAfterSeconds"`
}

type smsStatusResponse struct {
	RequestID string `json:"requestId"`
	Status    string `json:"status"`
	Error     string `json:"error"`
}
