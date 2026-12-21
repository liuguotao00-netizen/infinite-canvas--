package service

// PublicPaymentSettingsView 前端公开支付设置。
type PublicPaymentSettingsView struct {
	DefaultCurrency string `json:"defaultCurrency"`
	UsdCnyRate      string `json:"usdCnyRate"`
}
