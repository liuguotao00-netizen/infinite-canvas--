package payment

import (
	"strings"

	paymentsdk "mfncanvas/payment-sdk"
)

// ConfigField 渠道配置表单字段（复用 payment-sdk 权威定义，对齐插件清单 Configuration.Fields）。
type ConfigField = paymentsdk.ConfigField

// ExpiryPolicy 未支付关单时限策略（复用 payment-sdk 权威定义）。
type ExpiryPolicy = paymentsdk.ExpiryPolicy

func DefaultExpiryPolicy() ExpiryPolicy {
	return ExpiryPolicy{DefaultMinutes: 30, MinMinutes: 5, MaxMinutes: 1440}
}

// ExpiryPolicyForDescriptor 返回渠道生效的未支付关单时限策略：
// 优先采用插件 manifest 声明的合法边界（如支付FM 10/3/15 分钟），未声明或非法时回落默认 30/5/1440。
func ExpiryPolicyForDescriptor(desc Descriptor) ExpiryPolicy {
	return normalizeExpiryPolicy(desc.ExpiryPolicy)
}

func normalizeExpiryPolicy(policy ExpiryPolicy) ExpiryPolicy {
	if policy.MinMinutes > 0 && policy.MaxMinutes >= policy.MinMinutes &&
		policy.DefaultMinutes >= policy.MinMinutes && policy.DefaultMinutes <= policy.MaxMinutes {
		return policy
	}
	return DefaultExpiryPolicy()
}

// ConfigFieldsForDescriptor 优先返回插件 manifest 声明的配置字段；
// 仅当插件未提供字段时才按精确内置 providerID 回退，绝不将未知渠道误配为支付宝字段。
// 对支付宝渠道自动确保包含可选的 returnUrl 同步回跳字段，避免官方包清单缺失该项导致无法配置回跳地址。
func ConfigFieldsForDescriptor(desc Descriptor) []ConfigField {
	if len(desc.ConfigFields) > 0 {
		out := make([]ConfigField, len(desc.ConfigFields))
		for i, field := range desc.ConfigFields {
			copied := field
			if len(field.Values) > 0 {
				copied.Values = append([]string(nil), field.Values...)
			}
			out[i] = copied
		}
		return ensureAlipayReturnURLField(desc.ID, out)
	}
	return ConfigFieldsForProvider(desc.ID)
}

// ensureAlipayReturnURLField 为支付宝电脑网站支付确保存在可选的 returnUrl 同步回跳配置项（幂等）。
func ensureAlipayReturnURLField(providerID string, fields []ConfigField) []ConfigField {
	if strings.TrimSpace(providerID) != paymentpluginsProviderAlipayPage() {
		return fields
	}
	for _, field := range fields {
		if strings.TrimSpace(field.Name) == "returnUrl" {
			return fields
		}
	}
	return append(fields, ConfigField{
		Name:        "returnUrl",
		Type:        "url",
		Label:       "同步回跳地址",
		Description: "支付完成后浏览器同步跳回的页面地址（可选）。",
	})
}

// ConfigFieldsForProvider 仅对内置微信/支付宝渠道提供兜底配置字段，其他渠道必须由插件 manifest.Configuration.Fields 声明。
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
	case paymentpluginsProviderAlipayPage():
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
	default:
		return nil
	}
}

func paymentpluginsProviderWeChat() string {
	return "wechat-native"
}

func paymentpluginsProviderAlipayPage() string {
	return "alipay-page-pay"
}

// IdentityFieldsForDescriptor 优先使用插件声明的商户身份字段，未声明时再按精确内置 providerID 回退。
func IdentityFieldsForDescriptor(desc Descriptor) []string {
	if len(desc.IdentityFields) > 0 {
		return append([]string(nil), desc.IdentityFields...)
	}
	return IdentityFieldsForProvider(desc.ID)
}

func IdentityFieldsForProvider(providerID string) []string {
	switch strings.TrimSpace(providerID) {
	case "wechat-native":
		return []string{"appId", "mchId"}
	case "alipay-page-pay":
		return []string{"appId", "sellerId"}
	default:
		return nil
	}
}
