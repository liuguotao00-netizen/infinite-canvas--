package service

import (
	"errors"

	gorm "gorm.io/gorm"

	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	"net/url"
	"strings"
)

type AdminPaymentProviderView struct {
	ID                string                  `json:"id"`
	PluginID          string                  `json:"pluginId"`
	Name              string                  `json:"name"`
	Icon              string                  `json:"icon"`
	CheckoutMode      string                  `json:"checkoutMode"`
	Enabled           bool                    `json:"enabled"`
	Configured        bool                    `json:"configured"`
	CloseAfterMinutes int                     `json:"closeAfterMinutes"`
	ExpiryPolicy      payment.ExpiryPolicy    `json:"expiryPolicy"`
	MethodsField      string                  `json:"methodsField,omitempty"`
	Methods           []payment.PaymentMethod `json:"methods,omitempty"`
	ConfigID          string                  `json:"configId,omitempty"`
	Version           int64                   `json:"version"`
	NotifyURL         string                  `json:"notifyUrl,omitempty"`
	Values            map[string]string       `json:"values"`
	SecretConfigured  map[string]bool         `json:"secretConfigured"`
	ConfigFields      []payment.ConfigField   `json:"configFields"`
	UpdatedAt         string                  `json:"updatedAt,omitempty"`
	// RequiresReconfigure 配置快照的插件版本与当前插件版本不一致时为 true，管理端需提示重新保存配置。
	RequiresReconfigure bool `json:"requiresReconfigure"`
}

// ConfigNeedsReconfigure 判断配置快照的插件标识/版本是否已与当前运行插件不兼容。
func ConfigNeedsReconfigure(cfg *paymentmodel.PaymentProviderConfig, desc payment.Descriptor) bool {
	if cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
		return false
	}
	return strings.TrimSpace(cfg.PluginID) != strings.TrimSpace(desc.PluginID) ||
		strings.TrimSpace(cfg.PluginVersion) != strings.TrimSpace(desc.PluginVersion)
}

type UpdatePaymentProviderConfigRequest struct {
	Enabled           bool              `json:"enabled"`
	CloseAfterMinutes int               `json:"closeAfterMinutes"`
	Values            map[string]string `json:"values"`
}

func BuildAdminPaymentProviderView(store *gorm.DB, desc payment.Descriptor) (AdminPaymentProviderView, error) {
	policy := payment.ExpiryPolicyForDescriptor(desc)
	var declaredMethods []payment.PaymentMethod
	if len(desc.Methods) > 0 {
		declaredMethods = append([]payment.PaymentMethod(nil), desc.Methods...)
	}
	view := AdminPaymentProviderView{
		ID: desc.ID, PluginID: desc.PluginID, Name: desc.Name, Icon: desc.Icon, CheckoutMode: desc.CheckoutMode,
		CloseAfterMinutes: policy.DefaultMinutes, ExpiryPolicy: policy,
		MethodsField: strings.TrimSpace(desc.MethodsField), Methods: declaredMethods,
		Values: map[string]string{}, SecretConfigured: map[string]bool{},
		ConfigFields: payment.ConfigFieldsForDescriptor(desc),
	}
	cfg, err := paymentrepository.NewStore(store).LatestPaymentProviderConfig(desc.ID)
	if err != nil {
		return view, err
	}
	if cfg == nil || strings.TrimSpace(cfg.ConfigCipher) == "" {
		return view, nil
	}
	values, err := payment.ParseConfigCipher(cfg.ConfigCipher)
	if err != nil {
		return view, err
	}
	view.Configured = true
	view.Enabled = cfg.Enabled
	view.ConfigID = cfg.ID
	view.Version = cfg.Version
	if cfg.CloseAfterMinutes > 0 {
		view.CloseAfterMinutes = cfg.CloseAfterMinutes
	}
	view.UpdatedAt = cfg.CreatedAt
	view.RequiresReconfigure = ConfigNeedsReconfigure(cfg, desc)
	origin := strings.TrimRight(strings.TrimSpace(values["siteOrigin"]), "/")
	if origin != "" {
		view.NotifyURL = payment.NotifyURL(desc.ID, cfg.ID, origin)
	}
	for _, field := range view.ConfigFields {
		if field.Secret {
			view.SecretConfigured[field.Name] = strings.TrimSpace(values[field.Name]) != ""
			continue
		}
		view.Values[field.Name] = values[field.Name]
	}
	return view, nil
}

func ValidatePaymentPublicBaseURL(value string) error {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(value), "/"))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("服务器公网地址无效")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return errors.New("服务器公网地址必须是 http 或 https")
	}
	return nil
}
