package service

import (
	"strings"
	"testing"
)

func TestEnsurePaymentPluginLifecycleBlocksUpgradeWithActiveOrders(t *testing.T) {
	original := repositoryActivePaymentOrderCountForPlugin
	defer func() { repositoryActivePaymentOrderCountForPlugin = original }()
	repositoryActivePaymentOrderCountForPlugin = func(pluginID, pluginVersion string) (int64, error) {
		return 2, nil
	}
	err := EnsurePaymentPluginLifecycle(
		PaymentPluginManifest{PluginID: PaymentPluginAlipayPage, PluginVersion: "1.0.0", ProviderCount: 1},
		PaymentPluginManifest{PluginID: PaymentPluginAlipayPage, PluginVersion: "1.0.1", ProviderCount: 1},
	)
	if err == nil || !strings.Contains(err.Error(), "未完成订单") {
		t.Fatalf("expected active-order error, got %v", err)
	}
}

func TestEnsurePaymentPluginLifecycleAllowsSameVersion(t *testing.T) {
	called := false
	original := repositoryActivePaymentOrderCountForPlugin
	defer func() { repositoryActivePaymentOrderCountForPlugin = original }()
	repositoryActivePaymentOrderCountForPlugin = func(pluginID, pluginVersion string) (int64, error) {
		called = true
		return 0, nil
	}
	if err := EnsurePaymentPluginLifecycle(
		PaymentPluginManifest{PluginID: PaymentPluginAlipayPage, PluginVersion: "1.0.0", ProviderCount: 1},
		PaymentPluginManifest{PluginID: PaymentPluginAlipayPage, PluginVersion: "1.0.0", ProviderCount: 1},
	); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if called {
		t.Fatal("should not query orders for same version")
	}
}
