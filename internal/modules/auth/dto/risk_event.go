package dto

// RiskEvent 风控事件，记录短信发送被拒绝、配额超限、黑名单命中等情况。
type RiskEvent struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	PhoneMasked string `json:"phoneMasked"`
	IP          string `json:"ip"`
	DeviceID    string `json:"deviceId"`
	Scene       string `json:"scene"`
	Detail      string `json:"detail"`
	CreatedAt   string `json:"createdAt"`
}
