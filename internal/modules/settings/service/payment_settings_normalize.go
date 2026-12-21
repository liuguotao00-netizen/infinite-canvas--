package service

import (
	"strings"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/shared/paymentrules"
)

// NormalizePrivatePaymentSetting 归一化支付/销售通用配置。
// normalizeRate 由支付域提供（解析/格式化 USD/CNY 汇率）；为空时复用 shared/paymentrules 同一实现。
func NormalizePrivatePaymentSetting(setting settingsdto.PrivatePaymentSetting, normalizeRate func(string) string) settingsdto.PrivatePaymentSetting {
	setting.DefaultCurrency = strings.ToUpper(strings.TrimSpace(setting.DefaultCurrency))
	if setting.DefaultCurrency == "" {
		setting.DefaultCurrency = "CNY"
	}
	if setting.DefaultCurrency != "CNY" && setting.DefaultCurrency != "USD" {
		setting.DefaultCurrency = "CNY"
	}
	setting.UsdCnyRate = strings.TrimSpace(setting.UsdCnyRate)
	if setting.UsdCnyRate != "" {
		if normalizeRate != nil {
			setting.UsdCnyRate = normalizeRate(setting.UsdCnyRate)
		} else if micros, err := paymentrules.ParseUSDCnyRateMicros(setting.UsdCnyRate); err == nil {
			setting.UsdCnyRate = paymentrules.FormatUSDCnyRate(micros)
		}
	}
	return setting
}

// ParseUSDCnyRateMicros 解析 1 USD = N CNY；复用 paymentrules 唯一实现。
func ParseUSDCnyRateMicros(raw string) (int64, error) {
	return paymentrules.ParseUSDCnyRateMicros(raw)
}

// FormatUSDCnyRate 把微单位汇率格式化为去掉尾随 0 的十进制文本。
func FormatUSDCnyRate(micros int64) string {
	return paymentrules.FormatUSDCnyRate(micros)
}
