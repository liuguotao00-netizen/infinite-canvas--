package application

import (
	"strings"

	"gorm.io/gorm"

	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	settingssvc "mfncanvas/internal/modules/settings/service"
)

// normalizedPaymentSettings 是经过支付规则归一化后的支付设置。
type normalizedPaymentSettings struct {
	DefaultCurrency        string
	UsdCnyRate             string
	MembershipSalesEnabled bool
	StorageSalesEnabled    bool
}

func normalizePaymentSettings(value settingssvc.PaymentSettings) normalizedPaymentSettings {
	settings := normalizedPaymentSettings{
		DefaultCurrency:        strings.ToUpper(strings.TrimSpace(value.DefaultCurrency)),
		UsdCnyRate:             strings.TrimSpace(value.UsdCnyRate),
		MembershipSalesEnabled: value.MembershipSalesEnabled,
		StorageSalesEnabled:    value.StorageSalesEnabled,
	}
	if settings.DefaultCurrency == "" {
		settings.DefaultCurrency = "CNY"
	}
	if settings.DefaultCurrency != "CNY" && settings.DefaultCurrency != "USD" {
		settings.DefaultCurrency = "CNY"
	}
	if settings.UsdCnyRate != "" {
		if micros, err := payment.ParseUSDCnyRateMicros(settings.UsdCnyRate); err == nil {
			settings.UsdCnyRate = payment.FormatUSDCnyRate(micros)
		}
	}
	return settings
}

func readNormalizedPaymentSettings(store *gorm.DB) (normalizedPaymentSettings, error) {
	value, err := settingssvc.ReadPaymentSettings(store)
	if err != nil {
		return normalizedPaymentSettings{}, err
	}
	return normalizePaymentSettings(value), nil
}

func paymentRateMicrosFromSettings(store *gorm.DB) (int64, error) {
	settings, err := readNormalizedPaymentSettings(store)
	if err != nil {
		return 0, err
	}
	return payment.ParseUSDCnyRateMicros(settings.UsdCnyRate)
}

// PublicPaymentSettings 返回前端公开支付设置（默认币种与结算汇率）。
func (svc Service) PublicPaymentSettings() (paymentsvc.PublicPaymentSettingsView, error) {
	settings, err := readNormalizedPaymentSettings(svc.store)
	if err != nil {
		return paymentsvc.PublicPaymentSettingsView{}, err
	}
	return paymentsvc.PublicPaymentSettingsView{
		DefaultCurrency: settings.DefaultCurrency,
		UsdCnyRate:      settings.UsdCnyRate,
	}, nil
}
