package service

import (
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"

	paymentmodel "mfncanvas/internal/modules/payment/model"
	payment "mfncanvas/internal/modules/payment/service/gateway"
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
	store := testdb.OpenTestDB(t)
	cfg := payment.Config{"siteOrigin": "https://canvas.example.com", "appId": "app", "sellerId": "seller", "methods": `[{"id":"alipay","name":"支付宝"}]`}
	cipher, err := payment.ConfigCipher(cfg)
	if err != nil {
		t.Fatal(err)
	}
	row := paymentmodel.PaymentProviderConfig{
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

func TestBuildAdminPaymentProviderViewPrefersManifestConfigFieldsAndNoAlipayFallback(t *testing.T) {
	store := testdb.OpenTestDB(t)
	// 1. 第三方支付插件（epay/xunhupay/zhifufm）未声明 ConfigFields 时绝不回退为支付宝字段。
	for _, id := range []string{"epay", "xunhupay-aggregate", "zhifufm-pay"} {
		if fields := payment.ConfigFieldsForProvider(id); len(fields) != 0 {
			t.Fatalf("%s must not fallback to alipay fields, got %#v", id, fields)
		}
	}
	// 2. 插件声明了 ConfigFields 时，管理端视图优先使用插件字段并正确填充非敏感值与敏感标记。
	cfg := payment.Config{"siteOrigin": "https://pay.example.com", "pid": "1001", "key": "secret-key"}
	cipher, err := payment.ConfigCipher(cfg)
	if err != nil {
		t.Fatal(err)
	}
	row := paymentmodel.PaymentProviderConfig{
		ID: "ppc-epay", ProviderID: "epay", PluginID: "official-payment-epay", PluginVersion: "1.1.0",
		Version: 1, Enabled: true, CloseAfterMinutes: 30, ConfigCipher: cipher, ConfigDigest: "digest-epay", CreatedAt: "2026-12-24T00:00:00Z",
	}
	if err := store.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	desc := payment.Descriptor{
		ID: "epay", PluginID: "official-payment-epay", PluginVersion: "1.1.0", Name: "易支付", CheckoutMode: "redirect",
		ConfigFields: []payment.ConfigField{
			{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true},
			{Name: "pid", Type: "string", Label: "商户号 (pid)", Required: true},
			{Name: "key", Type: "password", Label: "商户密钥 (key)", Secret: true},
		},
	}
	view, err := BuildAdminPaymentProviderView(store, desc)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.ConfigFields) != 3 || view.ConfigFields[1].Name != "pid" {
		t.Fatalf("expected manifest config fields, got %#v", view.ConfigFields)
	}
	if view.Values["pid"] != "1001" || !view.SecretConfigured["key"] || view.Values["key"] != "" {
		t.Fatalf("unexpected values/secrets: values=%#v secret=%#v", view.Values, view.SecretConfigured)
	}
}

func TestBuildAdminPaymentProviderViewPropagatesExpiryPolicyValuesAndMethods(t *testing.T) {
	store := testdb.OpenTestDB(t)
	desc := payment.Descriptor{
		ID: "zhifufm-pay", PluginID: "official-payment-zhifufm", PluginVersion: "1.0.0",
		Name: "支付FM", CheckoutMode: "redirect",
		ExpiryPolicy: payment.ExpiryPolicy{DefaultMinutes: 10, MinMinutes: 3, MaxMinutes: 15},
		ConfigFields: []payment.ConfigField{
			{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true},
			{Name: "checkoutMode", Type: "string", Label: "收银方式", Default: "redirect", Values: []string{"redirect", "qr_code"}},
		},
	}
	view, err := BuildAdminPaymentProviderView(store, desc)
	if err != nil {
		t.Fatal(err)
	}
	if view.CloseAfterMinutes != 10 {
		t.Fatalf("default CloseAfterMinutes = %d, want 10", view.CloseAfterMinutes)
	}
	if view.ExpiryPolicy != desc.ExpiryPolicy {
		t.Fatalf("view.ExpiryPolicy = %+v, want %+v", view.ExpiryPolicy, desc.ExpiryPolicy)
	}
	if len(view.ConfigFields) != 2 || len(view.ConfigFields[1].Values) != 2 || view.ConfigFields[1].Values[1] != "qr_code" {
		t.Fatalf("view.ConfigFields values not propagated: %+v", view.ConfigFields)
	}
}
