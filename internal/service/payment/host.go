package payment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/service/secret"
)

var loadDefaultRegistry func() (*Registry, error)

// SetRegistryLoader 由 plugin runtime 在进程启动时注册，避免 payment ↔ pluginruntime 循环依赖。
func SetRegistryLoader(loader func() (*Registry, error)) {
	loadDefaultRegistry = loader
}

func DefaultRegistry() (*Registry, error) {
	if loadDefaultRegistry == nil {
		return nil, errors.New("支付插件运行时尚未初始化")
	}
	return loadDefaultRegistry()
}

// ConfigCipher 将 Provider Config JSON 加密后持久化。
func ConfigCipher(config Config) (string, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	return secret.Encrypt(string(raw))
}

// ParseConfigCipher 解密配置版本密文。
func ParseConfigCipher(raw string) (Config, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Config{}, errors.New("支付配置版本缺少密文")
	}
	plain, err := secret.Decrypt(raw)
	if err != nil {
		return Config{}, err
	}
	var config Config
	if err := json.Unmarshal([]byte(plain), &config); err != nil {
		return Config{}, err
	}
	return config, nil
}

func NotifyURL(providerID, configID, siteOrigin string) string {
	origin := strings.TrimRight(strings.TrimSpace(siteOrigin), "/")
	if origin == "" || strings.TrimSpace(providerID) == "" || strings.TrimSpace(configID) == "" {
		return ""
	}
	return origin + "/api/payments/notify/" + url.PathEscape(providerID) + "/" + url.PathEscape(configID)
}

// CheckoutPinned 用订单钉住的 Provider + 解密后的配置下单。
func CheckoutPinned(ctx context.Context, provider Provider, config Config, providerID, configID, merchantOrderNo, subject, currency, method, returnURL string, amountFen int64, expiresAt time.Time) (CheckoutResult, error) {
	if provider == nil {
		return CheckoutResult{}, errors.New("支付 Provider 不可用")
	}
	if amountFen <= 0 {
		return CheckoutResult{}, errors.New("支付金额无效")
	}
	if currency == "" {
		currency = "CNY"
	}
	siteOrigin := strings.TrimRight(strings.TrimSpace(config["siteOrigin"]), "/")
	return provider.CreateOrder(ctx, config, CreateRequest{
		MerchantOrderNo: merchantOrderNo,
		Description:     subject,
		AmountFen:       amountFen,
		Currency:        currency,
		Method:          strings.TrimSpace(method),
		ExpiresAt:       expiresAt,
		NotifyURL:       NotifyURL(providerID, configID, siteOrigin),
		ReturnURL:       strings.TrimSpace(returnURL),
	})
}

// RuntimeFromPinned 严格使用订单钉住的 Provider + 配置版本。
func RuntimeFromPinned(providerID, configCipher string) (Provider, Config, error) {
	registry, err := DefaultRegistry()
	if err != nil {
		return nil, nil, err
	}
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return nil, nil, errors.New("订单缺少 ProviderID")
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return nil, nil, fmt.Errorf("未知支付 Provider：%s", providerID)
	}
	config, err := ParseConfigCipher(configCipher)
	if err != nil {
		return nil, nil, err
	}
	return provider, config, nil
}
