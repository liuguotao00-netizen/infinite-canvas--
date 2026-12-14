package service

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/payment"
)

func normalizePrivatePaymentSetting(setting model.PrivatePaymentSetting) model.PrivatePaymentSetting {
	setting.DefaultCurrency = strings.ToUpper(strings.TrimSpace(setting.DefaultCurrency))
	if setting.DefaultCurrency == "" {
		setting.DefaultCurrency = "CNY"
	}
	if setting.DefaultCurrency != "CNY" && setting.DefaultCurrency != "USD" {
		setting.DefaultCurrency = "CNY"
	}
	setting.UsdCnyRate = strings.TrimSpace(setting.UsdCnyRate)
	if setting.UsdCnyRate != "" {
		if micros, err := payment.ParseUSDCnyRateMicros(setting.UsdCnyRate); err == nil {
			setting.UsdCnyRate = payment.FormatUSDCnyRate(micros)
		}
	}
	setting.Membership = normalizeMembershipSalesSetting(setting.Membership)
	return setting
}

func normalizeMembershipSalesSetting(setting model.MembershipSalesSetting) model.MembershipSalesSetting {
	return setting
}

func paymentRateMicrosFromSettings() (int64, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return 0, err
	}
	normalized := normalizePrivatePaymentSetting(settings.Private.Payment)
	return payment.ParseUSDCnyRateMicros(normalized.UsdCnyRate)
}

func PublicPaymentSettings() (map[string]any, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	normalized := normalizePrivatePaymentSetting(settings.Private.Payment)
	return map[string]any{
		"defaultCurrency": normalized.DefaultCurrency,
		"usdCnyRate":      normalized.UsdCnyRate,
	}, nil
}

// SaveAdminPaymentSettings 保存销售开关与结算汇率；渠道密钥走 PUT /api/admin/payment-providers/:id/config。
func SaveAdminPaymentSettings(input model.Settings) (model.Settings, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	saved = normalizeSettings(saved)
	settings := saved
	incoming := normalizePrivatePaymentSetting(input.Private.Payment)
	if incoming.UsdCnyRate != "" {
		if _, err := payment.ParseUSDCnyRateMicros(incoming.UsdCnyRate); err != nil {
			return model.Settings{}, errors.New(err.Error())
		}
	}
	settings.Private.Payment.Membership = incoming.Membership
	settings.Private.Payment.Storage = incoming.Storage
	settings.Private.Payment.DefaultCurrency = incoming.DefaultCurrency
	settings.Private.Payment.UsdCnyRate = incoming.UsdCnyRate
	settings = normalizeSettings(settings)
	result, err := repository.SaveSettings(settings, now())
	if err != nil {
		return model.Settings{}, err
	}
	return hidePrivateAPIKeys(result), nil
}
