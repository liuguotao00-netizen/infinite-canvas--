package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/payment"
)

type AdminPaymentProviderView struct {
	ID                string                `json:"id"`
	PluginID          string                `json:"pluginId"`
	Name              string                `json:"name"`
	Icon              string                `json:"icon"`
	CheckoutMode      string                `json:"checkoutMode"`
	Enabled           bool                  `json:"enabled"`
	Configured        bool                  `json:"configured"`
	CloseAfterMinutes int                   `json:"closeAfterMinutes"`
	ConfigID          string                `json:"configId,omitempty"`
	Version           int64                 `json:"version"`
	NotifyURL         string                `json:"notifyUrl,omitempty"`
	Values            map[string]string     `json:"values"`
	SecretConfigured  map[string]bool       `json:"secretConfigured"`
	ConfigFields      []payment.ConfigField `json:"configFields"`
	UpdatedAt         string                `json:"updatedAt,omitempty"`
}

type UpdatePaymentProviderConfigRequest struct {
	Enabled           bool              `json:"enabled"`
	CloseAfterMinutes int               `json:"closeAfterMinutes"`
	Values            map[string]string `json:"values"`
}

func AdminPaymentProviders() ([]AdminPaymentProviderView, error) {
	registry, err := payment.DefaultRegistry()
	if err != nil {
		return nil, err
	}
	items := make([]AdminPaymentProviderView, 0)
	for _, desc := range registry.Descriptors() {
		view, err := adminPaymentProviderView(desc)
		if err != nil {
			return nil, err
		}
		items = append(items, view)
	}
	return items, nil
}

func adminPaymentProviderView(desc payment.Descriptor) (AdminPaymentProviderView, error) {
	policy := payment.DefaultExpiryPolicy()
	view := AdminPaymentProviderView{
		ID: desc.ID, PluginID: desc.PluginID, Name: desc.Name, Icon: desc.Icon, CheckoutMode: desc.CheckoutMode,
		CloseAfterMinutes: policy.DefaultMinutes, Values: map[string]string{}, SecretConfigured: map[string]bool{},
		ConfigFields: payment.ConfigFieldsForProvider(desc.ID),
	}
	cfg, err := repository.LatestPaymentProviderConfig(desc.ID)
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
	view.CloseAfterMinutes = cfg.CloseAfterMinutes
	view.UpdatedAt = cfg.CreatedAt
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

func UpdatePaymentProviderConfig(providerID string, request UpdatePaymentProviderConfigRequest) (*AdminPaymentProviderView, error) {
	providerID = strings.TrimSpace(providerID)
	registry, err := payment.DefaultRegistry()
	if err != nil {
		return nil, err
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return nil, paymentUserError(errors.New("未知支付渠道"))
	}
	desc := provider.Descriptor()
	policy := payment.DefaultExpiryPolicy()
	if request.CloseAfterMinutes < policy.MinMinutes || request.CloseAfterMinutes > policy.MaxMinutes {
		return nil, paymentUserError(fmt.Errorf("未支付关闭时间必须为 %d-%d 分钟", policy.MinMinutes, policy.MaxMinutes))
	}
	values := payment.Config{}
	previousIdentity := map[string]string{}
	current, err := repository.LatestPaymentProviderConfig(providerID)
	if err != nil {
		return nil, err
	}
	if current != nil && strings.TrimSpace(current.ConfigCipher) != "" {
		values, err = payment.ParseConfigCipher(current.ConfigCipher)
		if err != nil {
			return nil, err
		}
		for _, field := range payment.IdentityFieldsForProvider(providerID) {
			previousIdentity[field] = strings.TrimSpace(values[field])
		}
	}
	if request.Values == nil {
		request.Values = map[string]string{}
	}
	for _, field := range payment.ConfigFieldsForProvider(providerID) {
		value, supplied := request.Values[field.Name]
		value = strings.TrimSpace(value)
		if field.Secret && (!supplied || value == "") {
			continue
		}
		if !supplied && field.Default != "" && strings.TrimSpace(values[field.Name]) == "" {
			value = field.Default
		}
		if field.Type == "bool" {
			if value == "true" || value == "1" || value == "yes" {
				value = "true"
			} else if value != "" {
				value = "false"
			}
		}
		values[field.Name] = value
	}
	for field, previous := range previousIdentity {
		if previous != "" && strings.TrimSpace(values[field]) != previous {
			count, err := repository.CountPaymentOrdersForProvider(providerID)
			if err != nil {
				return nil, err
			}
			if count > 0 {
				return nil, paymentUserError(errors.New("该渠道已有历史订单，不支持切换商户身份；请保持 " + field + " 不变"))
			}
			break
		}
	}
	if base := strings.TrimSpace(values["siteOrigin"]); base != "" {
		if err := validatePaymentPublicBaseURL(base); err != nil {
			return nil, paymentUserError(err)
		}
		values["siteOrigin"] = strings.TrimRight(base, "/")
	}
	if request.Enabled {
		if strings.TrimSpace(values["siteOrigin"]) == "" {
			return nil, paymentUserError(errors.New("启用支付渠道前必须填写服务器公网地址"))
		}
		if err := provider.ValidateConfig(values); err != nil {
			return nil, paymentUserError(err)
		}
	}
	plain, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	cipher, err := payment.ConfigCipher(values)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(plain)
	summary, _ := json.Marshal(payment.SummaryFromConfig(providerID, values))
	row := &model.PaymentProviderConfig{
		ProviderID: desc.ID, PluginID: desc.PluginID, PluginVersion: desc.PluginVersion,
		Enabled: request.Enabled, CloseAfterMinutes: request.CloseAfterMinutes,
		ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]), SummaryJSON: string(summary),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := repository.CreatePaymentProviderConfig(row); err != nil {
		return nil, err
	}
	view, err := adminPaymentProviderView(desc)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

func validatePaymentPublicBaseURL(value string) error {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(value), "/"))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("服务器公网地址无效")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return errors.New("服务器公网地址必须是 http 或 https")
	}
	return nil
}

func PaymentNotificationResponse(providerID string, success bool) (status int, contentType, body string) {
	registry, err := payment.DefaultRegistry()
	if err != nil || registry == nil {
		if success {
			return 204, "", ""
		}
		return 400, "", ""
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		if success {
			return 204, "", ""
		}
		return 400, "", ""
	}
	desc := provider.Descriptor()
	response := desc.NotificationFailure
	if success {
		response = desc.NotificationSuccess
	}
	status = response.Status
	if status == 0 {
		if success {
			status = 204
		} else {
			status = 400
		}
	}
	contentType = response.ContentType
	body = response.Body
	return status, contentType, body
}
