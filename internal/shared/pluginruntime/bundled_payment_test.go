package pluginruntime

import (
	"testing"

	"mfncanvas/internal/shared/protocol"
)

func TestBundledPaymentManifestsUseSiteOriginAndAlipaySellerID(t *testing.T) {
	for _, manifest := range bundledPaymentPluginManifests() {
		names := map[string]protocol.ManifestField{}
		for _, field := range manifest.Configuration.Fields {
			names[field.Name] = field
		}
		if _, ok := names["siteOrigin"]; !ok {
			t.Fatalf("%s manifest missing siteOrigin", manifest.Metadata.ID)
		}
		if _, ok := names["publicBaseUrl"]; ok {
			t.Fatalf("%s manifest still exposes publicBaseUrl", manifest.Metadata.ID)
		}
		if manifest.Metadata.ID == paymentPluginAlipayPage {
			seller, ok := names["sellerId"]
			if !ok || !seller.Required {
				t.Fatalf("alipay manifest sellerId must be present and required: %#v", seller)
			}
		}
	}
}
