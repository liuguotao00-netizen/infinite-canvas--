package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	audit "mfncanvas/internal/platform/audit"
)

func (svc Service) AdminPaymentProviders() ([]paymentsvc.AdminPaymentProviderView, error) {
	store := svc.store
	registry, err := svc.paymentRegistry()
	if err != nil {
		return nil, err
	}
	items := make([]paymentsvc.AdminPaymentProviderView, 0)
	for _, desc := range registry.Descriptors() {
		view, err := paymentsvc.BuildAdminPaymentProviderView(store, desc)
		if err != nil {
			return nil, err
		}
		items = append(items, view)
	}
	return items, nil
}

func (svc Service) UpdatePaymentProviderConfig(actorID, providerID string, request paymentsvc.UpdatePaymentProviderConfigRequest) (*paymentsvc.AdminPaymentProviderView, error) {
	store := svc.store
	providerID = strings.TrimSpace(providerID)
	registry, err := svc.paymentRegistry()
	if err != nil {
		return nil, err
	}
	provider, ok := registry.Get(providerID)
	if !ok {
		return nil, paymentUserError(paymentSafe("未知支付渠道"))
	}
	desc := provider.Descriptor()
	policy := payment.ExpiryPolicyForDescriptor(desc)
	if request.CloseAfterMinutes < policy.MinMinutes || request.CloseAfterMinutes > policy.MaxMinutes {
		return nil, paymentUserError(paymentSafe(fmt.Sprintf("未支付关闭时间必须为 %d-%d 分钟", policy.MinMinutes, policy.MaxMinutes)))
	}
	values := payment.Config{}
	previousIdentity := map[string]string{}
	current, err := paymentrepository.NewStore(store).LatestPaymentProviderConfig(providerID)
	if err != nil {
		return nil, err
	}
	if current != nil && strings.TrimSpace(current.ConfigCipher) != "" {
		values, err = payment.ParseConfigCipher(current.ConfigCipher)
		if err != nil {
			return nil, err
		}
		for _, field := range payment.IdentityFieldsForDescriptor(desc) {
			previousIdentity[field] = strings.TrimSpace(values[field])
		}
	}
	if request.Values == nil {
		request.Values = map[string]string{}
	}
	for _, field := range payment.ConfigFieldsForDescriptor(desc) {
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
		if len(field.Values) > 0 && value != "" {
			normalized, err := validateConfigFieldValues(field, value)
			if err != nil {
				return nil, paymentUserError(err)
			}
			value = normalized
		}
		values[field.Name] = value
	}
	for field, previous := range previousIdentity {
		if previous != "" && strings.TrimSpace(values[field]) != previous {
			count, err := paymentrepository.NewStore(store).CountPaymentOrdersForProvider(providerID)
			if err != nil {
				return nil, err
			}
			if count > 0 {
				return nil, paymentUserError(paymentSafe("该渠道已有历史订单，不支持切换商户身份；请保持 " + field + " 不变"))
			}
			break
		}
	}
	if base := strings.TrimSpace(values["siteOrigin"]); base != "" {
		if err := paymentsvc.ValidatePaymentPublicBaseURL(base); err != nil {
			return nil, paymentUserError(err)
		}
		values["siteOrigin"] = strings.TrimRight(base, "/")
	}
	if _, err := payment.MethodsFromConfig(values, desc); err != nil {
		return nil, paymentUserError(err)
	}
	if request.Enabled {
		if strings.TrimSpace(values["siteOrigin"]) == "" {
			return nil, paymentUserError(paymentSafe("启用支付渠道前必须填写服务器公网地址"))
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
	row := &paymentmodel.PaymentProviderConfig{
		ProviderID: desc.ID, PluginID: desc.PluginID, PluginVersion: desc.PluginVersion,
		Enabled: request.Enabled, CloseAfterMinutes: request.CloseAfterMinutes,
		ConfigCipher: cipher, ConfigDigest: hex.EncodeToString(digest[:]),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := paymentrepository.NewStore(tx).CreatePaymentProviderConfig(row); err != nil {
			return err
		}
		if strings.TrimSpace(actorID) != "" {
			return audit.AppendAdminAudit(tx, actorID, "payment_provider.config.update", "payment_provider", desc.ID, "保存支付渠道配置", map[string]any{
				"enabled": request.Enabled, "pluginId": desc.PluginID, "pluginVersion": desc.PluginVersion,
			})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	view, err := paymentsvc.BuildAdminPaymentProviderView(store, desc)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

func (svc Service) PaymentNotificationResponse(providerID string, success bool) (status int, contentType, body string) {
	registry, err := svc.paymentRegistry()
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

// validateConfigFieldValues 校验插件动态表单中声明了 Values 白名单的单选/多选字段，
// 确保提交值全部落在插件允许集合内，防止任意非法枚举值落库。
func validateConfigFieldValues(field payment.ConfigField, value string) (string, error) {
	allowed := make(map[string]struct{}, len(field.Values))
	for _, option := range field.Values {
		if trimmed := strings.TrimSpace(option); trimmed != "" {
			allowed[trimmed] = struct{}{}
		}
	}
	if len(allowed) == 0 {
		return value, nil
	}
	label := strings.TrimSpace(field.Label)
	if label == "" {
		label = field.Name
	}
	if strings.EqualFold(strings.TrimSpace(field.Type), "multiselect") {
		parts := strings.Split(value, ",")
		normalized := make([]string, 0, len(parts))
		seen := make(map[string]struct{}, len(parts))
		for _, raw := range parts {
			item := strings.TrimSpace(raw)
			if item == "" {
				return "", paymentSafe(fmt.Sprintf("配置项「%s」包含空选项", label))
			}
			if _, ok := allowed[item]; !ok {
				return "", paymentSafe(fmt.Sprintf("配置项「%s」包含不支持的选项：%s", label, item))
			}
			if _, dup := seen[item]; dup {
				continue
			}
			seen[item] = struct{}{}
			normalized = append(normalized, item)
		}
		return strings.Join(normalized, ","), nil
	}
	if _, ok := allowed[value]; !ok {
		return "", paymentSafe(fmt.Sprintf("配置项「%s」的值不在允许范围内：%s", label, value))
	}
	return value, nil
}
