package payment

import (
	"fmt"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

func DescriptorFromManifest(manifest protocol.Manifest, provider protocol.ManifestPaymentProvider) Descriptor {
	configFields := make([]ConfigField, 0, len(manifest.Configuration.Fields))
	for _, field := range manifest.Configuration.Fields {
		defaultValue := ""
		if field.Default != nil {
			defaultValue = strings.TrimSpace(fmt.Sprint(field.Default))
		}
		var values []string
		if len(field.Values) > 0 {
			values = make([]string, 0, len(field.Values))
			for _, item := range field.Values {
				if trimmed := strings.TrimSpace(item); trimmed != "" {
					values = append(values, trimmed)
				}
			}
		}
		configFields = append(configFields, ConfigField{
			Name:        strings.TrimSpace(field.Name),
			Type:        strings.TrimSpace(field.Type),
			Label:       FirstNonEmptyString(field.Label, field.Name),
			Required:    field.Required,
			Secret:      field.Secret,
			Default:     defaultValue,
			Description: strings.TrimSpace(field.Description),
			Values:      values,
		})
	}
	configFields = ensureAlipayReturnURLField(provider.ID, configFields)
	methods := make([]PaymentMethod, 0, len(provider.Methods))
	for _, method := range provider.Methods {
		id := strings.ToLower(strings.TrimSpace(method.ID))
		name := strings.TrimSpace(method.Label)
		if id == "" || name == "" {
			continue
		}
		methods = append(methods, PaymentMethod{
			ID:   id,
			Name: name,
			Icon: strings.TrimSpace(method.Icon),
		})
	}
	expiryPolicy := normalizeExpiryPolicy(ExpiryPolicy{
		DefaultMinutes: provider.ExpiryPolicy.DefaultMinutes,
		MinMinutes:     provider.ExpiryPolicy.MinMinutes,
		MaxMinutes:     provider.ExpiryPolicy.MaxMinutes,
	})
	return Descriptor{
		ID:                  provider.ID,
		PluginID:            manifest.Metadata.ID,
		PluginVersion:       manifest.Metadata.Version,
		Name:                FirstNonEmptyString(provider.Label, manifest.Metadata.Name),
		Icon:                provider.Icon,
		CheckoutMode:        FirstNonEmptyString(provider.CheckoutMode, "qr_code"),
		ExpiryPolicy:        expiryPolicy,
		IdentityFields:      append([]string(nil), provider.IdentityFields...),
		ConfigFields:        configFields,
		MethodsField:        strings.TrimSpace(provider.MethodsField),
		Methods:             methods,
		NotificationSuccess: NotificationResponse{Status: provider.NotificationSuccess.Status, ContentType: provider.NotificationSuccess.ContentType, Body: provider.NotificationSuccess.Body},
		NotificationFailure: NotificationResponse{Status: provider.NotificationFailure.Status, ContentType: provider.NotificationFailure.ContentType, Body: provider.NotificationFailure.Body},
	}
}
