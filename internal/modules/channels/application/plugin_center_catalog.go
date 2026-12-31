package application

import (
	"encoding/json"
	"strings"

	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

// pluginProtocolCatalog 直接从共享只读 pluginruntime.Center 投影当前已安装协议目录，
// 彻底解除 channels 模块对顶层 adminapp.Plugins 的反向回调耦合。
func (svc Service) pluginProtocolCatalog(capability string) ([]PluginProtocolItem, error) {
	if svc.deps.PluginCenter == nil {
		if svc.deps.PluginProtocolCatalog != nil {
			return svc.deps.PluginProtocolCatalog(capability)
		}
		return nil, nil
	}
	wantScope := protocol.SurfaceAdminSystemChannel
	wantCapability := protocol.Capability(strings.TrimSpace(capability))
	registry := svc.deps.PluginCenter.ProtocolRegistry()
	plugins := svc.deps.PluginCenter.List()
	out := make([]PluginProtocolItem, 0, len(plugins))
	for _, plugin := range plugins {
		for _, provider := range plugin.Manifest.Contributes.Providers {
			if !providerHasSurface(provider.Scopes, wantScope) {
				continue
			}
			if wantCapability != "" && !providerHasCapability(provider.Capabilities, wantCapability) {
				continue
			}
			caps := make([]string, 0, len(provider.Capabilities))
			for _, cat := range provider.Capabilities {
				caps = append(caps, string(cat))
			}
			entry := PluginProtocolItem{
				ID:                provider.ID,
				PluginID:          plugin.Manifest.ID,
				Name:              provider.Label,
				Version:           plugin.Manifest.Version,
				Enabled:           plugin.Status == "enabled",
				UnavailableReason: plugin.Error,
				Categories:        caps,
				ImageParameters:   provider.ImageParameters,
				VideoDrafts:       provider.VideoDrafts,
			}
			if registry != nil {
				if adapter, ok := registry.Resolve(provider.ID); ok {
					meta := adapter.Metadata()
					if len(meta.VideoDrafts) > 0 {
						entry.VideoDrafts = meta.VideoDrafts
					}
					if len(meta.ImageParameters) > 0 {
						entry.ImageParameters = meta.ImageParameters
					}
					if len(meta.VideoOutputs) > 0 {
						entry.VideoOutputs = meta.VideoOutputs
					}
					if meta.VideoModes != nil {
						entry.VideoModes = meta.VideoModes
					}
				}
				for _, rel := range registry.Releases(provider.ID) {
					if !rel.Selectable || rel.Registry == nil {
						continue
					}
					relAdapter, ok := rel.Registry.Get(provider.ID)
					if !ok || relAdapter == nil {
						continue
					}
					relMeta := relAdapter.Metadata()
					if !providerHasSurface(relMeta.Scopes, wantScope) {
						continue
					}
					if wantCapability != "" && !providerHasCapability(relMeta.Categories, wantCapability) {
						continue
					}
					entry.Releases = append(entry.Releases, PluginProtocolRelease{
						PluginID:        rel.PluginID,
						Version:         rel.Version,
						Current:         rel.Current,
						ImageParameters: relMeta.ImageParameters,
						VideoModes:      relMeta.VideoModes,
						VideoOutputs:    relMeta.VideoOutputs,
						VideoDrafts:     relMeta.VideoDrafts,
					})
				}
			}
			out = append(out, entry)
		}
	}
	return out, nil
}

// requestProtocolRecords 直接从共享只读 pluginruntime.Center 读取声明式协议快照与历史发行版，
// 替代原对 adminapp.Plugins.RequestProtocolRecords 的反向依赖。
func (svc Service) requestProtocolRecords() []RequestProtocolRecord {
	if svc.deps.PluginCenter == nil {
		if svc.deps.RequestProtocolRecords != nil {
			return svc.deps.RequestProtocolRecords()
		}
		return nil
	}
	snaps := svc.deps.PluginCenter.ExportSnapshot()
	out := make([]RequestProtocolRecord, 0, len(snaps))
	for _, record := range snaps {
		if len(record.View.Manifest.Contributes.PaymentProviders) > 0 {
			continue
		}
		var manifest protocol.Manifest
		if json.Unmarshal(record.Raw, &manifest) != nil || len(manifest.Contributes.Providers) == 0 {
			continue
		}
		editable := record.Source == "uploaded" && channelssvc.IsEditableDeclarativeProtocolManifest(manifest)
		history := make([]RequestProtocolHistoryRecord, 0, len(record.History))
		for index := len(record.History) - 1; index >= 0; index-- {
			release := record.History[index]
			verified, err := svc.deps.PluginCenter.VerifiedRequestManifest(record.Metadata.ID, release, record.Metadata.Enabled)
			if err != nil {
				continue
			}
			history = append(history, RequestProtocolHistoryRecord{
				Version: release.Version, SHA256: release.SHA256, Manifest: *verified,
			})
		}
		out = append(out, RequestProtocolRecord{
			Raw:          record.Raw,
			SHA256:       record.SHA256,
			Source:       record.Source,
			Status:       record.Status,
			UpdatedAt:    record.UpdatedAt,
			Editable:     editable,
			UpstreamKind: pluginUpstreamKind(record),
			History:      history,
		})
	}
	return out
}

func pluginUpstreamKind(record pluginruntime.ExportedRecord) string {
	if strings.TrimSpace(record.Source) != "" {
		return strings.TrimSpace(record.Source)
	}
	return "official"
}

func providerHasSurface(scopes []protocol.Surface, target protocol.Surface) bool {
	if target == "" {
		return true
	}
	for _, item := range scopes {
		if item == target {
			return true
		}
	}
	return false
}

func providerHasCapability(caps []protocol.Capability, target protocol.Capability) bool {
	for _, item := range caps {
		if item == target {
			return true
		}
	}
	return false
}
