package service

import (
	"strings"
	"testing"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	"mfncanvas/internal/platform/database"
)

func TestConfigFieldsSingleSourceSiteOriginAndAlipaySellerID(t *testing.T) {
	for _, providerID := range []string{"alipay-page-pay", "wechat-native"} {
		fields := payment.ConfigFieldsForProvider(providerID)
		names := map[string]payment.ConfigField{}
		for _, field := range fields {
			names[field.Name] = field
		}
		if _, ok := names["siteOrigin"]; !ok {
			t.Fatalf("%s missing siteOrigin field", providerID)
		}
		if _, ok := names["publicBaseUrl"]; ok {
			t.Fatalf("%s must not expose legacy publicBaseUrl field", providerID)
		}
	}
	seller, ok := fieldByName(payment.ConfigFieldsForProvider("alipay-page-pay"), "sellerId")
	if !ok || !seller.Required {
		t.Fatalf("alipay sellerId must be required: %#v", seller)
	}
}

func fieldByName(fields []payment.ConfigField, name string) (payment.ConfigField, bool) {
	for _, field := range fields {
		if field.Name == name {
			return field, true
		}
	}
	return payment.ConfigField{}, false
}

func TestBuildAdminPaymentProviderViewRequiresReconfigureOnPluginMismatch(t *testing.T) {
	store := database.OpenTestDB(t)
	cfg := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller", "methods": `[{"id":"alipay","name":"支付宝"}]`}
	cipher, err := payment.ConfigCipher(cfg)
	if err != nil {
		t.Fatal(err)
	}
	row := paymentdto.PaymentProviderConfig{
		ID: "ppc-1", ProviderID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0",
		Version: 1, Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: "digest", CreatedAt: "2026-12-19T00:00:00Z",
	}
	if err := store.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	desc := payment.Descriptor{ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect"}
	view, err := BuildAdminPaymentProviderView(store, desc)
	if err != nil {
		t.Fatal(err)
	}
	if !view.RequiresReconfigure {
		t.Fatalf("expected requiresReconfigure for mismatched plugin version: %#v", view)
	}
	desc.PluginVersion = "1.0.0"
	view, err = BuildAdminPaymentProviderView(store, desc)
	if err != nil {
		t.Fatal(err)
	}
	if view.RequiresReconfigure {
		t.Fatalf("same plugin version must not require reconfigure: %#v", view)
	}
	if !strings.Contains(view.NotifyURL, "/api/payments/notify/alipay-page-pay/ppc-1") {
		t.Fatalf("notify url = %q", view.NotifyURL)
	}
}
