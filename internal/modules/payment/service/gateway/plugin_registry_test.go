package payment

import (
	"testing"

	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

func paymentTestManifest(pluginID string, providerIDs ...string) protocol.Manifest {
	contributions := make([]protocol.ManifestPaymentProvider, 0, len(providerIDs))
	for _, id := range providerIDs {
		contributions = append(contributions, protocol.ManifestPaymentProvider{ID: id, Label: id, CheckoutMode: "qr_code"})
	}
	return protocol.Manifest{
		APIVersion:  "yingce.plugin/v1",
		Metadata:    protocol.Metadata{ID: pluginID, Version: "1.0.0", Name: pluginID, Enabled: true},
		Runtime:     protocol.ManifestRuntime{Backend: "rpc", CommandHint: "test-plugin"},
		Contributes: protocol.ManifestContributions{PaymentProviders: contributions},
	}
}

func TestBuildPluginRegistryDoesNotKeepPartiallyInvalidPluginProviders(t *testing.T) {
	t.Setenv("PAYMENT_TEST_PLUGIN_CMD", "/bin/true")
	plugins := []pluginruntime.PaymentPluginSpec{
		{ID: "plugin-good", Enabled: true, Manifest: paymentTestManifest("plugin-good", "provider-good")},
		{ID: "plugin-dup-self", Enabled: true, Manifest: paymentTestManifest("plugin-dup-self", "provider-dup", "provider-dup")},
		{ID: "plugin-dup-other", Enabled: true, Manifest: paymentTestManifest("plugin-dup-other", "provider-good")},
	}
	result, err := BuildPluginRegistry(t.TempDir(), plugins)
	if err != nil {
		t.Fatal(err)
	}
	if result.Registry == nil {
		t.Fatal("registry is nil")
	}
	if _, ok := result.Registry.Get("provider-good"); !ok {
		t.Fatal("valid provider missing from registry")
	}
	for _, invalidID := range []string{"plugin-dup-self", "plugin-dup-other"} {
		if result.Invalid[invalidID] == "" {
			t.Fatalf("plugin %s should be invalid", invalidID)
		}
	}
	if len(result.Registry.Providers()) != 1 {
		t.Fatalf("registry providers = %d, want 1", len(result.Registry.Providers()))
	}
	if result.Invalid["plugin-good"] != "" {
		t.Fatalf("valid plugin marked invalid: %s", result.Invalid["plugin-good"])
	}
}
