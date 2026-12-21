package initschema

// RiskEvent 风控事件，记录短信发送被拒绝、配额超限、黑名单命中等情况。
type RiskEvent struct {
	ID          string `json:"id" gorm:"primaryKey"`
	Type        string `json:"type" gorm:"size:64;index"`
	PhoneMasked string `json:"phoneMasked" gorm:"size:32"`
	IP          string `json:"ip" gorm:"size:64;index"`
	DeviceID    string `json:"deviceId" gorm:"size:128"`
	Scene       string `json:"scene" gorm:"size:32"`
	Detail      string `json:"detail" gorm:"size:512"`
	CreatedAt   string `json:"createdAt" gorm:"size:64;index"`
}

// RiskEventList 风控事件分页结果。
type RiskEventList struct {
	Items []RiskEvent `json:"items"`
	Total int         `json:"total"`
}
