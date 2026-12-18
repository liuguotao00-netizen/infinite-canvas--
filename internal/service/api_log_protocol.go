package service

import (
	"strings"

	"mfncanvas/internal/model"
)

// protocolAnalyticsMeta 解析任务所用声明式协议对应的插件包、版本与提供方。
func protocolAnalyticsMeta(providerID, digest, bindingJSON string) model.APICallProtocol {
	meta := model.APICallProtocol{}
	if binding, err := decodeTaskProtocolBinding(strings.TrimSpace(bindingJSON)); err == nil {
		meta.ProtocolPluginID = strings.TrimSpace(binding.PluginID)
		meta.ProtocolPluginVersion = strings.TrimSpace(binding.Version)
		meta.ProtocolProviderID = strings.TrimSpace(binding.ProviderID)
	}
	providerID = strings.TrimSpace(providerID)
	digest = strings.TrimSpace(digest)
	if registry, err := activeProtocolRegistry(); err == nil && registry != nil && providerID != "" {
		if meta.ProtocolPluginID == "" {
			if release, relErr := selectModelRelease(registry, providerID, digest); relErr == nil && strings.TrimSpace(release.PluginID) != "" {
				meta.ProtocolPluginID = strings.TrimSpace(release.PluginID)
				meta.ProtocolPluginVersion = firstNonEmpty(meta.ProtocolPluginVersion, strings.TrimSpace(release.Version))
			}
		}
		if adapter, ok := registry.Resolve(providerID); ok {
			metadata := adapter.Metadata()
			meta.ProtocolProviderID = firstNonEmpty(meta.ProtocolProviderID, strings.TrimSpace(metadata.ID), providerID)
			meta.ProtocolPluginID = firstNonEmpty(meta.ProtocolPluginID, strings.TrimSpace(metadata.PluginID))
			meta.ProtocolPluginVersion = firstNonEmpty(meta.ProtocolPluginVersion, strings.TrimSpace(metadata.Version))
		}
		if meta.ProtocolProviderID == "" {
			meta.ProtocolProviderID = providerID
		}
	}
	if meta.ProtocolPluginID != "" && meta.ProtocolPluginName == "" {
		meta.ProtocolPluginName = protocolPluginDisplayName(meta.ProtocolPluginID)
	}
	return meta
}

func protocolPluginDisplayName(pluginID string) string {
	items, err := PluginRuntimeList()
	if err != nil {
		return ""
	}
	for _, item := range items {
		if strings.TrimSpace(item.Manifest.ID) == pluginID {
			return strings.TrimSpace(item.Manifest.Name)
		}
	}
	return ""
}
