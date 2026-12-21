package payment

import (
	"strings"
	"testing"
)

func TestEnsurePaymentPluginLifecycleBlocksUpgradeWithActiveOrders(t *testing.T) {
	guard := NewLifecycle(func(pluginID, pluginVersion string) (int64, error) {
		return 2, nil
	})
	err := guard.CheckUpgrade(
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "1.0.0", ProviderCount: 1},
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "1.0.1", ProviderCount: 1},
	)
	if err == nil || !strings.Contains(err.Error(), "未完成订单") {
		t.Fatalf("expected active-order error, got %v", err)
	}
}

func TestEnsurePaymentPluginLifecycleAllowsSameVersion(t *testing.T) {
	called := false
	guard := NewLifecycle(func(pluginID, pluginVersion string) (int64, error) {
		called = true
		return 0, nil
	})
	if err := guard.CheckUpgrade(
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "1.0.0", ProviderCount: 1},
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "1.0.0", ProviderCount: 1},
	); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if called {
		t.Fatal("should not query orders for same version")
	}
}

func TestPaymentPluginLifecycleRejectsMissingVersions(t *testing.T) {
	guard := NewLifecycle(func(string, string) (int64, error) { return 0, nil })
	if err := guard.CheckUpgrade(
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "", ProviderCount: 1},
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "1.0.1", ProviderCount: 1},
	); err == nil {
		t.Fatal("current plugin missing version must block upgrade")
	}
	if err := guard.CheckUpgrade(
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "1.0.0", ProviderCount: 1},
		PaymentPluginManifest{PluginID: "alipay-page", PluginVersion: "", ProviderCount: 1},
	); err == nil {
		t.Fatal("next plugin missing version must block upgrade")
	}
}
