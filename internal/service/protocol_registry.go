package service

import (
	"context"
	"errors"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

var errProtocolRegistryUnavailable = errors.New("协议运行时未初始化")

// 仅单测注入；生产必须走 plugin runtime。
var overrideProtocolRegistry *protocol.Registry

func setProtocolRegistryForTest(registry *protocol.Registry) {
	overrideProtocolRegistry = registry
}

// ProtocolRegistry returns the active declarative protocol registry from plugin runtime.
func ProtocolRegistry() (*protocol.Registry, error) {
	if overrideProtocolRegistry != nil {
		return overrideProtocolRegistry, nil
	}
	center, err := mustPluginCenter()
	if err != nil {
		return nil, err
	}
	registry := center.ProtocolRegistry()
	if registry == nil {
		return nil, errProtocolRegistryUnavailable
	}
	return registry, nil
}

// ResolveDeclarativeProvider looks up a protocol provider id in the runtime registry.
func ResolveDeclarativeProvider(providerID string) (protocol.Adapter, bool, error) {
	return ResolveDeclarativeProviderContext(context.Background(), providerID)
}

// ResolveDeclarativeProviderContext resolves a provider using ctx registry when present, else plugin runtime.
func ResolveDeclarativeProviderContext(ctx context.Context, providerID string) (protocol.Adapter, bool, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return nil, false, nil
	}
	if adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, providerID); ok {
		return adapter, true, nil
	}
	registry, err := ProtocolRegistry()
	if err != nil {
		return nil, false, err
	}
	adapter, ok := registry.Resolve(providerID)
	if !ok || adapter.Metadata().Execution != "declarative" {
		return nil, false, nil
	}
	return adapter, true, nil
}

// IsDeclarativeProtocol reports whether id is served by the plugin protocol registry.
func IsDeclarativeProtocol(id string) (bool, error) {
	_, ok, err := ResolveDeclarativeProvider(id)
	return ok, err
}
