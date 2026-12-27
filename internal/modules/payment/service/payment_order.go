package service

import (
	gorm "gorm.io/gorm"

	paymentmodel "mfncanvas/internal/modules/payment/model"

	"errors"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	"strings"
)

type PaymentOrderCreateResult struct {
	OrderID      string `json:"orderId"`
	QRCode       string `json:"qrCode"`
	CheckoutMode string `json:"checkoutMode,omitempty"`
	ProviderID   string `json:"providerId,omitempty"`
}

type CreatePaymentOrderRequest struct {
	ProductID      string `json:"productId"`
	ProviderID     string `json:"providerId"`
	Method         string `json:"method"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func EnsurePinnedProviderConfig(store *gorm.DB, providerID string) (*paymentmodel.PaymentProviderConfig, error) {
	cfg, err := paymentrepository.NewStore(store).LatestPaymentProviderConfig(providerID)
	if err != nil {
		return nil, err
	}
	if cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
		return nil, errors.New("支付配置版本未就绪，请先在后台按渠道保存支付配置")
	}
	return cfg, nil
}

type UserCreditsSummaryView struct {
	Credits                  float64 `json:"credits"`
	SignupBonusMicrocredits  int64   `json:"signupBonusMicrocredits"`
	CheckinBonusMicrocredits int64   `json:"checkinBonusMicrocredits"`
	CheckedInToday           bool    `json:"checkedInToday"`
}

// EnabledPaymentProvider 用户端可选支付渠道。
type EnabledPaymentProvider struct {
	ProviderID          string                  `json:"providerId"`
	PluginID            string                  `json:"pluginId"`
	Version             string                  `json:"version,omitempty"`
	Name                string                  `json:"name"`
	Icon                string                  `json:"icon,omitempty"`
	CheckoutMode        string                  `json:"checkoutMode,omitempty"`
	Enabled             bool                    `json:"enabled"`
	ConfigID            string                  `json:"configId"`
	CloseAfterMinutes   int                     `json:"closeAfterMinutes"`
	SettlementCurrency  string                  `json:"settlementCurrency"`
	Methods             []payment.PaymentMethod `json:"methods"`
	RequiresReconfigure bool                    `json:"requiresReconfigure,omitempty"`
}
