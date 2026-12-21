package service

import (
	"testing"

	"mfncanvas/internal/shared/protocol"
)

func TestValidateGenerationInterfaceAcceptsInstalledProvider(t *testing.T) {
	registry, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	info := protocol.Metadata{ID: "fixture-video", Version: "1.0.0", Name: "Fixture", Enabled: true, Categories: []protocol.Capability{protocol.CapabilityVideo}}
	if err := registry.Register(protocol.UnavailableAdapter{Info: info}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateGenerationInterfaceWithRegistry(registry, "video", "fixture-video"); err != nil {
		t.Fatalf("expected installed video protocol: %v", err)
	}
}

func TestValidateGenerationInterfaceRejectsMissing(t *testing.T) {
	registry, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateGenerationInterfaceWithRegistry(registry, "video", "not-a-real-protocol"); err == nil {
		t.Fatal("expected missing protocol error")
	}
}
