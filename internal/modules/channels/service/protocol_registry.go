package service

import (
	"context"
	"fmt"
	"mfncanvas/internal/platform/config"
	"os"
	"path/filepath"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

type protocolRegistryContextKey struct{}

// emptyProtocolRegistry 返回空的不可变注册表哨兵（每次构造无状态实例，避免包级共享可变状态）。
func emptyProtocolRegistry() *protocol.Registry {
	registry, _ := protocol.NewRegistry()
	return registry
}

func WithProtocolRegistry(ctx context.Context, registry *protocol.Registry) context.Context {
	return context.WithValue(ctx, protocolRegistryContextKey{}, registry)
}

func ProtocolRegistryFromContext(ctx context.Context) (*protocol.Registry, bool) {
	registry, ok := ctx.Value(protocolRegistryContextKey{}).(*protocol.Registry)
	return registry, ok && registry != nil
}

func ProtocolAdapterForContext(ctx context.Context, id string) (protocol.Adapter, bool) {
	registry, _ := ctx.Value(protocolRegistryContextKey{}).(*protocol.Registry)
	if registry == nil {
		registry = emptyProtocolRegistry()
	}
	return registry.Resolve(strings.TrimSpace(id))
}

func DeclarativeProtocolAdapterForContext(ctx context.Context, id string) (protocol.Adapter, bool) {
	adapter, ok := ProtocolAdapterForContext(ctx, id)
	if !ok || adapter.Metadata().Execution != "declarative" {
		return nil, false
	}
	return adapter, true
}

func AgentProtocolAdapterForContext(ctx context.Context, id string) (protocol.AgentAdapter, bool) {
	registry, _ := ctx.Value(protocolRegistryContextKey{}).(*protocol.Registry)
	if registry == nil {
		registry = emptyProtocolRegistry()
	}
	adapter, ok := registry.Resolve(strings.TrimSpace(id))
	if !ok || adapter.Metadata().Execution != "declarative" {
		return nil, false
	}
	agentAdapter, ok := adapter.(protocol.AgentAdapter)
	if !ok {
		return nil, false
	}
	capability, ok := adapter.(protocol.AgentCapability)
	return agentAdapter, ok && capability.AgentAvailable()
}

// LoadBundledOfficialRegistryForTest 仅供单测从 plugin-packages 装载注册表；生产路径禁止调用。
// 单测仅调用一次，这里保持无包级缓存，避免引入需要生命周期管理的全局状态。
func LoadBundledOfficialRegistryForTest() *protocol.Registry {
	directory, err := OfficialPluginPackageDir()
	if err != nil {
		return emptyProtocolRegistry()
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return emptyProtocolRegistry()
	}
	adapters := make([]protocol.Adapter, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".yingce-plugin") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			return emptyProtocolRegistry()
		}
		pkg, err := protocol.ParsePluginPackage(data)
		if err != nil {
			return emptyProtocolRegistry()
		}
		providers, err := protocol.LoadInstalledProviders(pkg.ManifestRaw)
		if err != nil {
			return emptyProtocolRegistry()
		}
		adapters = append(adapters, providers...)
	}
	registry, err := protocol.NewRegistry(adapters...)
	if err != nil {
		return emptyProtocolRegistry()
	}
	return registry
}

func OfficialPluginPackageDir() (string, error) {
	if configured := strings.TrimSpace(config.Cfg.CanvasOfficialPluginDir); configured != "" {
		info, err := os.Stat(configured)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("CANVAS_OFFICIAL_PLUGIN_DIR 不是可读目录：%s", configured)
		}
		return configured, nil
	}
	workingDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	candidates := []string{"/app/plugin-packages"}
	current := workingDir
	for range 8 {
		candidates = append(candidates, filepath.Join(current, "plugin-packages"))
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("未找到官方插件目录 plugin-packages")
}
