package application

import (
	"context"
	"strings"

	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

type protocolMetadataProvider interface {
	Metadata() protocol.Metadata
}

// withAdapterProtocolAnalytics 在声明式协议执行统一出口将 adapter 的插件元数据写入 ctx，
// 保证所有同步/异步/Agent 直连/探测/轮询/取消请求落盘 api_call_logs 时都携带权威协议插件信息。
func withAdapterProtocolAnalytics(ctx context.Context, adapter protocolMetadataProvider) context.Context {
	ctx = kernel.EnsureContext(ctx)
	if adapter == nil {
		return ctx
	}
	md := adapter.Metadata()
	return withProtocolAnalytics(ctx, logsdto.APICallProtocol{
		ProtocolPluginID:      strings.TrimSpace(md.PluginID),
		ProtocolPluginName:    strings.TrimSpace(md.Name),
		ProtocolPluginVersion: strings.TrimSpace(md.Version),
		ProtocolProviderID:    strings.TrimSpace(md.ID),
	})
}

func withProtocolAnalytics(ctx context.Context, proto logsdto.APICallProtocol) context.Context {
	ctx = kernel.EnsureContext(ctx)
	if proto.ProtocolPluginID == "" && proto.ProtocolProviderID == "" && proto.ProtocolPluginName == "" && proto.ProtocolPluginVersion == "" {
		return ctx
	}
	meta := logssvc.ProviderAnalyticsFromContext(ctx)
	meta.APICallProtocol.ProtocolPluginID = kernel.FirstNonBlankRaw(proto.ProtocolPluginID, meta.APICallProtocol.ProtocolPluginID)
	meta.APICallProtocol.ProtocolPluginName = kernel.FirstNonBlankRaw(proto.ProtocolPluginName, meta.APICallProtocol.ProtocolPluginName)
	meta.APICallProtocol.ProtocolPluginVersion = kernel.FirstNonBlankRaw(proto.ProtocolPluginVersion, meta.APICallProtocol.ProtocolPluginVersion)
	meta.APICallProtocol.ProtocolProviderID = kernel.FirstNonBlankRaw(proto.ProtocolProviderID, meta.APICallProtocol.ProtocolProviderID)
	return context.WithValue(ctx, logssvc.ProviderAnalyticsKey{}, meta)
}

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
	trimmedBinding := strings.TrimSpace(bindingJSON)
	if trimmedBinding != "" {
		if binding, err := generationsvc.DecodeTaskProtocolBinding(trimmedBinding); err == nil {
			meta.PluginID = strings.TrimSpace(binding.PluginID)
			meta.PluginVersion = strings.TrimSpace(binding.Version)
			meta.ProviderID = strings.TrimSpace(binding.ProviderID)
		}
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
			meta.PluginName = kernel.FirstNonBlankRaw(meta.PluginName, strings.TrimSpace(metadata.Name))
			meta.PluginVersion = kernel.FirstNonBlankRaw(meta.PluginVersion, strings.TrimSpace(metadata.Version))
		}
	}
	if r.plugins != nil {
		if meta.PluginID == "" && providerID != "" {
			for _, item := range r.plugins.List() {
				if strings.TrimSpace(item.Manifest.ID) == providerID {
					meta.PluginID = strings.TrimSpace(item.Manifest.ID)
					meta.PluginName = kernel.FirstNonBlankRaw(meta.PluginName, strings.TrimSpace(item.Manifest.Name))
					meta.PluginVersion = kernel.FirstNonBlankRaw(meta.PluginVersion, strings.TrimSpace(item.Manifest.Version))
					if meta.ProviderID == "" && len(item.Manifest.Contributes.Providers) == 1 {
						meta.ProviderID = strings.TrimSpace(item.Manifest.Contributes.Providers[0].ID)
					} else if meta.ProviderID == "" && len(item.Manifest.Contributes.Workflows) > 0 {
						meta.ProviderID = strings.TrimSpace(item.Manifest.Contributes.Workflows[0].ProviderID)
					}
					break
				}
			}
		}
		if meta.PluginID != "" && (meta.PluginName == "" || meta.PluginVersion == "") {
			for _, item := range r.plugins.List() {
				if strings.TrimSpace(item.Manifest.ID) == meta.PluginID {
					meta.PluginName = kernel.FirstNonBlankRaw(meta.PluginName, strings.TrimSpace(item.Manifest.Name))
					meta.PluginVersion = kernel.FirstNonBlankRaw(meta.PluginVersion, strings.TrimSpace(item.Manifest.Version))
					break
				}
			}
		}
	}
	if meta.ProviderID == "" && meta.PluginID == "" && providerID != "" {
		meta.ProviderID = providerID
	}
	return meta
}
