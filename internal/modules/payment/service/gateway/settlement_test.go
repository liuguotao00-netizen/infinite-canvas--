package payment

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mfncanvas/internal/shared/protocol"
)

func TestDescriptorFromManifestParsesValuesExpiryPolicyMethodsAndAlipayReturnURL(t *testing.T) {
	t.Run("易支付 manifest 完整透传 values、methodsField、methods 与 expiryPolicy", func(t *testing.T) {
		pkgPath := filepath.Join("..", "..", "..", "..", "..", "plugin-packages", "official-payment-epay.yingce-plugin")
		raw, err := os.ReadFile(pkgPath)
		if err != nil {
			t.Fatalf("read epay package: %v", err)
		}
		pkg, err := protocol.ParsePluginPackage(raw)
		if err != nil {
			t.Fatalf("parse epay package: %v", err)
		}
		if len(pkg.Manifest.Contributes.PaymentProviders) != 1 {
			t.Fatalf("epay payment providers = %d, want 1", len(pkg.Manifest.Contributes.PaymentProviders))
		}
		desc := DescriptorFromManifest(pkg.Manifest, pkg.Manifest.Contributes.PaymentProviders[0])
		if desc.MethodsField != "payTypes" {
			t.Fatalf("MethodsField = %q, want payTypes", desc.MethodsField)
		}
		if desc.ExpiryPolicy != (ExpiryPolicy{DefaultMinutes: 10, MinMinutes: 5, MaxMinutes: 1440}) {
			t.Fatalf("ExpiryPolicy = %+v", desc.ExpiryPolicy)
		}
		if len(desc.Methods) != 4 || desc.Methods[0].ID != "alipay" || desc.Methods[0].Name != "支付宝" || desc.Methods[0].Icon != "brand:alipay" {
			t.Fatalf("Methods = %+v", desc.Methods)
		}
		var payTypesField ConfigField
		for _, f := range desc.ConfigFields {
			if f.Name == "payTypes" {
				payTypesField = f
				break
			}
		}
		wantValues := []string{"alipay", "wxpay", "qqpay", "usdt"}
		if !reflect.DeepEqual(payTypesField.Values, wantValues) {
			t.Fatalf("payTypes.Values = %v, want %v", payTypesField.Values, wantValues)
		}
	})

	t.Run("支付FM manifest 透传 10/3/15 分钟 ExpiryPolicy 与 checkoutMode 枚举值", func(t *testing.T) {
		pkgPath := filepath.Join("..", "..", "..", "..", "..", "plugin-packages", "official-payment-zhifufm.yingce-plugin")
		raw, err := os.ReadFile(pkgPath)
		if err != nil {
			t.Fatalf("read zhifufm package: %v", err)
		}
		pkg, err := protocol.ParsePluginPackage(raw)
		if err != nil {
			t.Fatalf("parse zhifufm package: %v", err)
		}
		desc := DescriptorFromManifest(pkg.Manifest, pkg.Manifest.Contributes.PaymentProviders[0])
		wantPolicy := ExpiryPolicy{DefaultMinutes: 10, MinMinutes: 3, MaxMinutes: 15}
		if ExpiryPolicyForDescriptor(desc) != wantPolicy {
			t.Fatalf("zhifufm ExpiryPolicy = %+v, want %+v", desc.ExpiryPolicy, wantPolicy)
		}
		var checkoutModeField ConfigField
		for _, f := range desc.ConfigFields {
			if f.Name == "checkoutMode" {
				checkoutModeField = f
				break
			}
		}
		if !reflect.DeepEqual(checkoutModeField.Values, []string{"redirect", "qr_code"}) {
			t.Fatalf("checkoutMode.Values = %v, want [redirect qr_code]", checkoutModeField.Values)
		}
	})

	t.Run("支付宝官方包自动补齐可选 returnUrl 且不重复", func(t *testing.T) {
		pkgPath := filepath.Join("..", "..", "..", "..", "..", "plugin-packages", "official-payment-alipay-page.yingce-plugin")
		raw, err := os.ReadFile(pkgPath)
		if err != nil {
			t.Fatalf("read alipay package: %v", err)
		}
		pkg, err := protocol.ParsePluginPackage(raw)
		if err != nil {
			t.Fatalf("parse alipay package: %v", err)
		}
		desc := DescriptorFromManifest(pkg.Manifest, pkg.Manifest.Contributes.PaymentProviders[0])
		fields := ConfigFieldsForDescriptor(desc)
		count := 0
		var returnURLField ConfigField
		for _, f := range fields {
			if f.Name == "returnUrl" {
				count++
				returnURLField = f
			}
		}
		if count != 1 || returnURLField.Required || returnURLField.Type != "url" {
			t.Fatalf("alipay returnUrl field count=%d field=%+v", count, returnURLField)
		}
	})
}

func TestMethodsFromConfigEpayPayTypesAndResolvePaymentMethod(t *testing.T) {
	epayDesc := Descriptor{
		ID:           "epay",
		PluginID:     "official-payment-epay",
		MethodsField: "payTypes",
		Methods: []PaymentMethod{
			{ID: "alipay", Name: "支付宝", Icon: "brand:alipay"},
			{ID: "wxpay", Name: "微信支付", Icon: "brand:wechat-pay"},
			{ID: "qqpay", Name: "QQ 钱包", Icon: "brand:qq-pay"},
			{ID: "usdt", Name: "USDT", Icon: "brand:usdt"},
		},
	}

	t.Run("逗号分隔 payTypes 匹配插件清单元数据并打通 ResolvePaymentMethod", func(t *testing.T) {
		methods, err := MethodsFromConfig(Config{"payTypes": "alipay,wxpay,qqpay,usdt"}, epayDesc)
		if err != nil {
			t.Fatalf("MethodsFromConfig: %v", err)
		}
		if len(methods) != 4 {
			t.Fatalf("len(methods) = %d, want 4", len(methods))
		}
		if methods[1] != (PaymentMethod{ID: "wxpay", Name: "微信支付", Icon: "brand:wechat-pay"}) {
			t.Fatalf("wxpay method = %+v", methods[1])
		}
		chosen, err := ResolvePaymentMethod(methods, "WXPAY")
		if err != nil || chosen != "wxpay" {
			t.Fatalf("ResolvePaymentMethod(WXPAY) = %q, %v", chosen, err)
		}
		if _, err := ResolvePaymentMethod(methods, ""); err == nil || !strings.Contains(err.Error(), "请选择支付方式") {
			t.Fatalf("expected error for missing method with multiple options, got %v", err)
		}
		if _, err := ResolvePaymentMethod(methods, "bank"); err == nil {
			t.Fatal("expected error for unsupported method")
		}
	})

	t.Run("支持目录外 id:名称 扩展语法与去重", func(t *testing.T) {
		methods, err := MethodsFromConfig(Config{"payTypes": "alipay, bank:网银支付, alipay"}, epayDesc)
		if err != nil {
			t.Fatalf("MethodsFromConfig: %v", err)
		}
		want := []PaymentMethod{
			{ID: "alipay", Name: "支付宝", Icon: "brand:alipay"},
			{ID: "bank", Name: "网银支付", Icon: ""},
		}
		if !reflect.DeepEqual(methods, want) {
			t.Fatalf("got %+v, want %+v", methods, want)
		}
	})

	t.Run("兼容 JSON 对象数组与 JSON 字符串数组", func(t *testing.T) {
		methods, err := MethodsFromConfig(Config{"payTypes": `["alipay","usdt"]`}, epayDesc)
		if err != nil {
			t.Fatalf("JSON string array: %v", err)
		}
		if len(methods) != 2 || methods[0].Icon != "brand:alipay" || methods[1].Icon != "brand:usdt" {
			t.Fatalf("JSON string array methods = %+v", methods)
		}

		legacy, err := MethodsFromConfig(Config{"methods": `[{"id":"alipay","name":"支付宝"}]`})
		if err != nil || len(legacy) != 1 || legacy[0].ID != "alipay" {
			t.Fatalf("legacy JSON object array = %+v err=%v", legacy, err)
		}
	})

	t.Run("payTypes 为空时默认启用清单声明的全部目录方式", func(t *testing.T) {
		methods, err := MethodsFromConfig(Config{}, epayDesc)
		if err != nil {
			t.Fatalf("empty payTypes: %v", err)
		}
		if len(methods) != 4 {
			t.Fatalf("default methods len = %d, want 4", len(methods))
		}
	})

	t.Run("拒绝非法支付方式 ID 与超过 20 种上限", func(t *testing.T) {
		if _, err := MethodsFromConfig(Config{"payTypes": "alipay,bad id!"}, epayDesc); err == nil {
			t.Fatal("expected invalid payment method id error")
		}
		many := make([]string, 0, 21)
		for i := 0; i < 21; i++ {
			many = append(many, "m"+string(rune('a'+i)))
		}
		if _, err := MethodsFromConfig(Config{"payTypes": strings.Join(many, ",")}, epayDesc); err == nil {
			t.Fatal("expected max 20 payment methods error")
		}
	})
}
