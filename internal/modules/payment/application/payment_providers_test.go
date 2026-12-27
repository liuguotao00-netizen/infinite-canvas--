package application

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
)

func newPaymentTestServiceWithProvider(t *testing.T, provider payment.Provider) Service {
	t.Helper()
	store := openPaymentTestStore(t)
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(func(string, []pluginruntime.PaymentPluginSpec) (pluginruntime.PaymentBuildResult, error) {
		return pluginruntime.PaymentBuildResult{Registry: registry, Invalid: map[string]string{}, Digests: map[string]string{}}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return New(store, center)
}

func TestUpdatePaymentProviderConfigEnforcesPluginExpiryPolicyEpayPayTypesAndAlipayReturnURL(t *testing.T) {
	t.Run("支付FM 动态 ExpiryPolicy (3-15 分钟) 校验生效", func(t *testing.T) {
		zhifufm := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "zhifufm-pay", PluginID: "official-payment-zhifufm", PluginVersion: "1.0.0",
				Name: "支付FM", Icon: "assets/icon.svg", CheckoutMode: "redirect",
				ExpiryPolicy: payment.ExpiryPolicy{DefaultMinutes: 10, MinMinutes: 3, MaxMinutes: 15},
				ConfigFields: []payment.ConfigField{
					{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true},
					{Name: "merchantNum", Type: "string", Label: "商户号", Required: true},
					{Name: "secretKey", Type: "password", Label: "密钥", Required: true, Secret: true},
					{Name: "checkoutMode", Type: "string", Label: "收银方式", Default: "redirect", Values: []string{"redirect", "qr_code"}},
				},
			},
		}
		svc := newPaymentTestServiceWithProvider(t, zhifufm)

		// 低于 3 分钟或高于 15 分钟必须按插件策略拒绝。
		for _, minutes := range []int{2, 16, 30} {
			if _, err := svc.UpdatePaymentProviderConfig("admin-1", "zhifufm-pay", paymentsvc.UpdatePaymentProviderConfigRequest{
				Enabled: true, CloseAfterMinutes: minutes,
				Values: map[string]string{"siteOrigin": "https://pay.example.com", "merchantNum": "10001", "secretKey": "sec"},
			}); err == nil || !strings.Contains(err.Error(), "3-15") {
				t.Fatalf("minutes=%d expected 3-15 error, got %v", minutes, err)
			}
		}
		// 3 分钟和 15 分钟边界均应允许保存。
		view, err := svc.UpdatePaymentProviderConfig("admin-1", "zhifufm-pay", paymentsvc.UpdatePaymentProviderConfigRequest{
			Enabled: true, CloseAfterMinutes: 3,
			Values: map[string]string{"siteOrigin": "https://pay.example.com", "merchantNum": "10001", "secretKey": "sec"},
		})
		if err != nil {
			t.Fatalf("save zhifufm 3min: %v", err)
		}
		if view.CloseAfterMinutes != 3 || view.ExpiryPolicy.MinMinutes != 3 || view.ExpiryPolicy.MaxMinutes != 15 {
			t.Fatalf("unexpected zhifufm view: %+v", view)
		}
	})

	t.Run("易支付 payTypes 保存校验并在已启用渠道列表输出带图标的多支付方式", func(t *testing.T) {
		epay := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "epay", PluginID: "official-payment-epay", PluginVersion: "1.1.0",
				Name: "易支付", Icon: "assets/icon.svg", CheckoutMode: "redirect",
				ExpiryPolicy: payment.ExpiryPolicy{DefaultMinutes: 10, MinMinutes: 5, MaxMinutes: 1440},
				MethodsField: "payTypes",
				Methods: []payment.PaymentMethod{
					{ID: "alipay", Name: "支付宝", Icon: "brand:alipay"},
					{ID: "wxpay", Name: "微信支付", Icon: "brand:wechat-pay"},
					{ID: "qqpay", Name: "QQ 钱包", Icon: "brand:qq-pay"},
					{ID: "usdt", Name: "USDT", Icon: "brand:usdt"},
				},
				ConfigFields: []payment.ConfigField{
					{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true},
					{Name: "pid", Type: "string", Label: "商户号", Required: true},
					{Name: "payTypes", Type: "multiselect", Label: "启用的支付方式", Default: "alipay,wxpay", Values: []string{"alipay", "wxpay", "qqpay", "usdt"}},
				},
			},
		}
		svc := newPaymentTestServiceWithProvider(t, epay)

		// 非法 payTypes 保存时即拒绝。
		if _, err := svc.UpdatePaymentProviderConfig("admin-1", "epay", paymentsvc.UpdatePaymentProviderConfigRequest{
			Enabled: true, CloseAfterMinutes: 10,
			Values: map[string]string{"siteOrigin": "https://pay.example.com", "pid": "1001", "payTypes": "alipay,INVALID ID!"},
		}); err == nil {
			t.Fatal("invalid payTypes must be rejected on save")
		}

		// 合法多方式保存后，用户端列表返回完整 ID/Name/Icon。
		if _, err := svc.UpdatePaymentProviderConfig("admin-1", "epay", paymentsvc.UpdatePaymentProviderConfigRequest{
			Enabled: true, CloseAfterMinutes: 10,
			Values: map[string]string{"siteOrigin": "https://pay.example.com", "pid": "1001", "payTypes": "alipay,wxpay,qqpay,usdt"},
		}); err != nil {
			t.Fatalf("save epay config: %v", err)
		}
		enabled, err := svc.ListEnabledPaymentProviders()
		if err != nil {
			t.Fatalf("ListEnabledPaymentProviders: %v", err)
		}
		if len(enabled) != 1 || len(enabled[0].Methods) != 4 {
			t.Fatalf("enabled providers = %+v, want 1 provider with 4 methods", enabled)
		}
		if enabled[0].Methods[1].ID != "wxpay" || enabled[0].Methods[1].Name != "微信支付" || enabled[0].Methods[1].Icon != "brand:wechat-pay" {
			t.Fatalf("epay wxpay method metadata mismatch: %+v", enabled[0].Methods[1])
		}
	})

	t.Run("支付宝官方清单缺失 returnUrl 时仍支持配置并持久化回显", func(t *testing.T) {
		alipay := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "1.0.0",
				Name: "支付宝电脑网站支付", Icon: "brand:alipay", CheckoutMode: "redirect",
				ConfigFields: []payment.ConfigField{
					{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true},
					{Name: "appId", Type: "string", Label: "AppID", Required: true},
					{Name: "sellerId", Type: "string", Label: "PID", Required: true},
				},
			},
		}
		svc := newPaymentTestServiceWithProvider(t, alipay)
		view, err := svc.UpdatePaymentProviderConfig("admin-1", "alipay-page-pay", paymentsvc.UpdatePaymentProviderConfigRequest{
			Enabled: true, CloseAfterMinutes: 30,
			Values: map[string]string{
				"siteOrigin": "https://pay.example.com",
				"appId":      "202100001",
				"sellerId":   "208800001",
				"returnUrl":  "https://pay.example.com/wallet/return",
			},
		})
		if err != nil {
			t.Fatalf("save alipay config with returnUrl: %v", err)
		}
		if view.Values["returnUrl"] != "https://pay.example.com/wallet/return" {
			t.Fatalf("alipay returnUrl not persisted/returned: %+v", view.Values)
		}
	})
}

// A-M07：动态表单声明了 Values 白名单的 select / 单选 / multiselect 字段必须严格校验，非法值返回 400。
func TestUpdatePaymentProviderConfigValidatesConfigFieldValuesWhitelist(t *testing.T) {
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "epay-whitelist", PluginID: "official-payment-epay", PluginVersion: "1.1.0",
			Name: "易支付白名单测试", Icon: "assets/icon.svg", CheckoutMode: "redirect",
			ExpiryPolicy: payment.ExpiryPolicy{DefaultMinutes: 10, MinMinutes: 5, MaxMinutes: 1440},
			MethodsField: "payTypes",
			ConfigFields: []payment.ConfigField{
				{Name: "siteOrigin", Type: "url", Label: "服务器公网地址", Required: true},
				{Name: "signMode", Type: "select", Label: "签名模式", Default: "md5", Values: []string{"md5", "rsa"}},
				{Name: "checkoutMode", Type: "string", Label: "收银方式", Default: "redirect", Values: []string{"redirect", "qr_code"}},
				{Name: "payTypes", Type: "multiselect", Label: "支付方式", Default: "alipay,wxpay", Values: []string{"alipay", "wxpay", "qqpay"}},
			},
		},
	}
	svc := newPaymentTestServiceWithProvider(t, provider)

	assertBadRequest := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected 400 BadRequest error, got nil")
		}
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
			t.Fatalf("expected HTTP 400 AppError, got %#v (%v)", err, err)
		}
	}

	t.Run("select 字段非法枚举值被 400 拒绝", func(t *testing.T) {
		_, err := svc.UpdatePaymentProviderConfig("admin-1", "epay-whitelist", paymentsvc.UpdatePaymentProviderConfigRequest{
			Enabled: false, CloseAfterMinutes: 10,
			Values: map[string]string{"signMode": "sha1"},
		})
		assertBadRequest(t, err)
	})

	t.Run("带 Values 的单选字段非法值被 400 拒绝", func(t *testing.T) {
		_, err := svc.UpdatePaymentProviderConfig("admin-1", "epay-whitelist", paymentsvc.UpdatePaymentProviderConfigRequest{
			Enabled: false, CloseAfterMinutes: 10,
			Values: map[string]string{"checkoutMode": "popup"},
		})
		assertBadRequest(t, err)
	})

	t.Run("multiselect 字段包含非法项或空项被 400 拒绝", func(t *testing.T) {
		for _, bad := range []string{"alipay,unknown", "alipay,", ",wxpay", "usdt"} {
			_, err := svc.UpdatePaymentProviderConfig("admin-1", "epay-whitelist", paymentsvc.UpdatePaymentProviderConfigRequest{
				Enabled: false, CloseAfterMinutes: 10,
				Values: map[string]string{"payTypes": bad},
			})
			assertBadRequest(t, err)
		}
	})

	t.Run("合法 select 与 multiselect 通过校验并规范化存储", func(t *testing.T) {
		view, err := svc.UpdatePaymentProviderConfig("admin-1", "epay-whitelist", paymentsvc.UpdatePaymentProviderConfigRequest{
			Enabled: true, CloseAfterMinutes: 10,
			Values: map[string]string{
				"siteOrigin":   "https://pay.example.com",
				"signMode":     "rsa",
				"checkoutMode": "qr_code",
				"payTypes":     "alipay, wxpay, alipay",
			},
		})
		if err != nil {
			t.Fatalf("valid whitelist config rejected: %v", err)
		}
		if view.Values["signMode"] != "rsa" || view.Values["checkoutMode"] != "qr_code" || view.Values["payTypes"] != "alipay,wxpay" {
			t.Fatalf("unexpected persisted values: %+v", view.Values)
		}
	})
}
