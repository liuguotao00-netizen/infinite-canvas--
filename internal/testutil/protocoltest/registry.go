package protocoltest

import (
	"os"
	"path/filepath"
	"strings"

	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
)

func emptyProtocolRegistry() *protocol.Registry {
	registry, _ := protocol.NewRegistry()
	return registry
}

// LoadBundledOfficialRegistryForTest 仅供单测从 plugin-packages 装载官方协议注册表；生产路径禁止调用。
func LoadBundledOfficialRegistryForTest() *protocol.Registry {
	directory, err := channelssvc.OfficialPluginPackageDir()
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
