package sms

// QueuePayload 短信发送队列消息。
type QueuePayload struct {
	RequestID string `json:"requestId"`
	Phone     string `json:"phone"`
	Code      string `json:"code"`
	Scene     string `json:"scene"`
	Provider  string `json:"provider"`
}
