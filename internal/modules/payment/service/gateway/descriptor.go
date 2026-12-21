package payment

import "mfncanvas/internal/shared/protocol"

func DescriptorFromManifest(manifest protocol.Manifest, provider protocol.ManifestPaymentProvider) Descriptor {
	return Descriptor{
		ID:                  provider.ID,
		PluginID:            manifest.Metadata.ID,
		PluginVersion:       manifest.Metadata.Version,
		Name:                FirstNonEmptyString(provider.Label, manifest.Metadata.Name),
		Icon:                provider.Icon,
		CheckoutMode:        FirstNonEmptyString(provider.CheckoutMode, "qr_code"),
		IdentityFields:      append([]string(nil), provider.IdentityFields...),
		NotificationSuccess: NotificationResponse{Status: provider.NotificationSuccess.Status, ContentType: provider.NotificationSuccess.ContentType, Body: provider.NotificationSuccess.Body},
		NotificationFailure: NotificationResponse{Status: provider.NotificationFailure.Status, ContentType: provider.NotificationFailure.ContentType, Body: provider.NotificationFailure.Body},
	}
}
