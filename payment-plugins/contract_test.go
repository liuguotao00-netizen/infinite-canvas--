package paymentplugins

import (
	"net/http"
	"strings"
	"testing"

	payment "mfncanvas/internal/modules/payment/service/gateway"
)

func TestPaymentProviderDescriptorsMatchHostConfigSpecs(t *testing.T) {
	alipay := NewAlipayProvider(http.DefaultClient)
	wechat := NewWeChatProvider(http.DefaultClient, "")
	providers := []struct {
		descriptor Descriptor
		required   []string
	}{
		{alipay.Descriptor(), []string{"appId", "sellerId", "merchantPrivateKey", "alipayPublicKey"}},
		{wechat.Descriptor(), []string{"appId", "mchId", "merchantSerialNo", "merchantPrivateKey", "apiV3Key", "wechatPayPublicKeyId", "wechatPayPublicKey"}},
	}
	for _, item := range providers {
		id := item.descriptor.ID
		fields := map[string]payment.ConfigField{}
		for _, field := range payment.ConfigFieldsForProvider(id) {
			fields[field.Name] = field
		}
		if _, ok := fields["siteOrigin"]; !ok {
			t.Fatalf("%s host config fields missing siteOrigin", id)
		}
		if _, ok := fields["publicBaseUrl"]; ok {
			t.Fatalf("%s host config fields still exposes publicBaseUrl", id)
		}
		for _, required := range item.required {
			field, ok := fields[required]
			if !ok {
				t.Fatalf("%s provider requires %s but host config fields missing it", id, required)
			}
			if !field.Required {
				t.Fatalf("%s provider requires %s but host config field is not required", id, required)
			}
		}
		hostIdentity := payment.IdentityFieldsForProvider(id)
		if strings.Join(hostIdentity, ",") != strings.Join(item.descriptor.IdentityFields, ",") {
			t.Fatalf("%s identity fields drift: host=%v provider=%v", id, hostIdentity, item.descriptor.IdentityFields)
		}
	}
}

func TestAlipayProviderRejectsMissingSellerID(t *testing.T) {
	provider := NewAlipayProvider(http.DefaultClient)
	err := provider.ValidateConfig(Config{
		"appId": "app", "merchantPrivateKey": "key", "alipayPublicKey": "pub",
	})
	if err == nil || !strings.Contains(err.Error(), "sellerId") {
		t.Fatalf("missing sellerId must be rejected: %v", err)
	}
}

func TestPaymentProviderRequiresInjectedOutboundClient(t *testing.T) {
	for name, fn := range map[string]func(){
		"alipay": func() { NewAlipayProvider(nil) },
		"wechat": func() { NewWeChatProvider(nil, "") },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("nil outbound client must panic as internal contract")
				}
			}()
			fn()
		})
	}
}
