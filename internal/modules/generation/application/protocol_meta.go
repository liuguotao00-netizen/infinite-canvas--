package application

import (
	"strings"

	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

// ProtocolMeta 是任务协议埋点元数据投影。
type ProtocolMeta struct {
	PluginID      string
	PluginName    string
	PluginVersion string
	ProviderID    string
}

// ProtocolMetaResolver 从插件运行时与任务协议绑定解析协议元数据。
type ProtocolMetaResolver struct {
	plugins *pluginruntime.Center
}

func NewProtocolMetaResolver(plugins *pluginruntime.Center) ProtocolMetaResolver {
	return ProtocolMetaResolver{plugins: plugins}
}

// ProtocolAnalyticsMeta 解析任务所用声明式协议对应的插件包、版本与提供方。
func (r ProtocolMetaResolver) ProtocolAnalyticsMeta(providerID, digest, bindingJSON string) ProtocolMeta {
	meta := ProtocolMeta{}
	if binding, err := generationsvc.DecodeTaskProtocolBinding(strings.TrimSpace(bindingJSON)); err == nil {
		meta.PluginID = strings.TrimSpace(binding.PluginID)
		meta.PluginVersion = strings.TrimSpace(binding.Version)
		meta.ProviderID = strings.TrimSpace(binding.ProviderID)
	}
	providerID = strings.TrimSpace(providerID)
	digest = strings.TrimSpace(digest)
	var registry *protocol.Registry
	if r.plugins != nil {
		registry = r.plugins.ProtocolRegistry()
	}
	if registry != nil && providerID != "" {
		if meta.PluginID == "" {
			if release, err := channelssvc.SelectModelRelease(registry, providerID, digest); err == nil && strings.TrimSpace(release.PluginID) != "" {
				meta.PluginID = strings.TrimSpace(release.PluginID)
				meta.PluginVersion = kernel.FirstNonBlankRaw(meta.PluginVersion, strings.TrimSpace(release.Version))
			}
		}
		if adapter, ok := registry.Resolve(providerID); ok {
			metadata := adapter.Metadata()
			meta.ProviderID = kernel.FirstNonBlankRaw(meta.ProviderID, strings.TrimSpace(metadata.ID), providerID)
			meta.PluginID = kernel.FirstNonBlankRaw(meta.PluginID, strings.TrimSpace(metadata.PluginID))
			meta.PluginVersion = kernel.FirstNonBlankRaw(meta.PluginVersion, strings.TrimSpace(metadata.Version))
		}
		if meta.ProviderID == "" {
			meta.ProviderID = providerID
		}
	}
	if meta.PluginID != "" && meta.PluginName == "" && r.plugins != nil {
		for _, item := range r.plugins.List() {
			if strings.TrimSpace(item.Manifest.ID) == meta.PluginID {
				meta.PluginName = strings.TrimSpace(item.Manifest.Name)
				break
			}
		}
	}
	return meta
}
