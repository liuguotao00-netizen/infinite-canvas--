package payment

import "strings"

// ConfigField 渠道配置表单字段（对齐影策清单 Configuration.Fields）。
type ConfigField struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // string|textarea|password|url|bool
	Label       string `json:"label"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret,omitempty"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description,omitempty"`
}

// ExpiryPolicy 未支付关单时限策略。
type ExpiryPolicy struct {
	DefaultMinutes int `json:"defaultMinutes"`
	MinMinutes     int `json:"minMinutes"`
	MaxMinutes     int `json:"maxMinutes"`
}

func DefaultExpiryPolicy() ExpiryPolicy {
	return ExpiryPolicy{DefaultMinutes: 30, MinMinutes: 5, MaxMinutes: 1440}
}

func ConfigFieldsForProvider(providerID string) []ConfigField {
	common := []ConfigField{
		{Name: "settlementCurrency", Type: "string", Label: "结算货币", Required: true, Default: "CNY", Description: "渠道实收货币，通常为 CNY。"},
		{Name: "methods", Type: "textarea", Label: "支付方式 JSON", Description: `例如 [{"id":"alipay","name":"支付宝"}]；留空则渠道无默认方式。`},
	}
	switch strings.TrimSpace(providerID) {
	case paymentpluginsProviderWeChat():
		return append([]ConfigField{
			{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true, Description: "用于生成微信支付回调地址，必须可被微信访问。"},
			{Name: "appId", Type: "string", Label: "AppID", Required: true},
			{Name: "mchId", Type: "string", Label: "商户号", Required: true},
			{Name: "merchantSerialNo", Type: "string", Label: "商户证书序列号", Required: true},
			{Name: "merchantPrivateKey", Type: "textarea", Label: "商户 API 私钥", Required: true, Secret: true},
			{Name: "apiV3Key", Type: "password", Label: "APIv3 密钥", Required: true, Secret: true},
			{Name: "wechatPayPublicKeyId", Type: "string", Label: "微信支付公钥 ID", Required: true},
			{Name: "wechatPayPublicKey", Type: "textarea", Label: "微信支付公钥", Required: true, Secret: true},
		}, common...)
	default:
		return append([]ConfigField{
			{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true, Description: "用于生成支付宝异步通知地址。"},
			{Name: "appId", Type: "string", Label: "应用 AppID", Required: true},
			{Name: "sellerId", Type: "string", Label: "支付宝商户 PID", Required: true},
			{Name: "merchantPrivateKey", Type: "textarea", Label: "应用私钥", Required: true, Secret: true},
			{Name: "alipayPublicKey", Type: "textarea", Label: "支付宝公钥", Required: true, Secret: true},
			{Name: "gateway", Type: "url", Label: "支付宝网关", Default: "https://openapi.alipay.com/gateway.do"},
			{Name: "sandbox", Type: "bool", Label: "沙箱环境", Default: "false"},
			{Name: "returnUrl", Type: "url", Label: "同步回跳地址"},
		}, common...)
	}
}

func paymentpluginsProviderWeChat() string {
	return "wechat-native"
}

func IdentityFieldsForProvider(providerID string) []string {
	switch strings.TrimSpace(providerID) {
	case "wechat-native":
		return []string{"appId", "mchId"}
	case "alipay-page-pay":
		return []string{"appId", "sellerId"}
	default:
		return []string{"appId"}
	}
}

func SummaryFromConfig(providerID string, values Config) map[string]any {
	switch strings.TrimSpace(providerID) {
	case "wechat-native":
		return map[string]any{"appId": values["appId"], "mchId": values["mchId"], "merchantSerialNo": values["merchantSerialNo"]}
	case "alipay-page-pay":
		return map[string]any{"appId": values["appId"], "sellerId": values["sellerId"], "gateway": values["gateway"]}
	default:
		return map[string]any{"appId": values["appId"], "sandbox": values["sandbox"], "returnUrl": values["returnUrl"]}
	}
}
