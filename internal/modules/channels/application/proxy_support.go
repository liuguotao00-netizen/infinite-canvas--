package application

import (
	"net/http"
	"strings"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

// CanUseRemoteModelChannel 登录用户默认可使用云端渠道。
func CanUseRemoteModelChannel(actor Actor) bool {
	return actor.ID != "" && actor.Role != "guest"
}

// UserCanUseRemoteModelChannel 登录用户默认可使用云端渠道。
func (svc Service) UserCanUseRemoteModelChannel(actor Actor) bool {
	return CanUseRemoteModelChannel(actor)
}

// SelectModelChannelForModel 按模型名/指定渠道选择启用的系统渠道。
func (svc Service) SelectModelChannelForModel(modelName, channelID string) (channelsdto.ModelChannel, error) {
	return channelssvc.SelectModelChannelForModel(svc.store, modelName, channelID)
}

// HTTPClientForChannel 返回按渠道超时配置的出站客户端。
func (svc Service) HTTPClientForChannel(channel channelsdto.ModelChannel) *http.Client {
	timeout := channel.Timeout
	if timeout <= 0 {
		timeout = 600
	}
	if svc.deps.Pool == nil {
		return nil
	}
	return svc.deps.Pool.OutboundHTTPClient(time.Duration(timeout) * time.Second)
}

// BuildModelChannelURL 拼接渠道请求地址。
func (svc Service) BuildModelChannelURL(channel channelsdto.ModelChannel, path string) string {
	return channelssvc.BuildModelChannelURL(channel, path)
}

// ProxyProtocolMeta 是 AI 代理出站请求解析出的协议插件元数据投影。
type ProxyProtocolMeta struct {
	PluginID      string
	PluginName    string
	PluginVersion string
	ProviderID    string
}

// ResolveProxyChannelModelProtocol 按渠道模型绑定与协议注册表解析 AI 代理请求使用的协议插件元数据；
// 若模型未单独绑定声明式协议则回落渠道 APIFormat，供 api_call_logs 完整记录协议来源。
func (svc Service) ResolveProxyChannelModelProtocol(channel channelsdto.ModelChannel, modelKey string) ProxyProtocolMeta {
	protocolID, release := channelssvc.BuildChannelModelProtocolBinding(svc.store, channel, modelKey)
	protocolID = strings.TrimSpace(protocolID)
	meta := ProxyProtocolMeta{ProviderID: protocolID}
	if protocolID != "" {
		if registry, err := svc.protocolRegistry(); err == nil && registry != nil {
			selectedRegistry := registry
			if selected, selErr := channelssvc.SelectModelRelease(registry, protocolID, release); selErr == nil {
				if selected.Registry != nil {
					selectedRegistry = selected.Registry
				}
				if id := strings.TrimSpace(selected.PluginID); id != "" {
					meta.PluginID = id
				}
				if version := strings.TrimSpace(selected.Version); version != "" {
					meta.PluginVersion = version
				}
			}
			if adapter, ok := selectedRegistry.Resolve(protocolID); ok {
				md := adapter.Metadata()
				if id := strings.TrimSpace(md.ID); id != "" {
					meta.ProviderID = id
				}
				if meta.PluginID == "" {
					meta.PluginID = strings.TrimSpace(md.PluginID)
				}
				if meta.PluginName == "" {
					meta.PluginName = strings.TrimSpace(md.Name)
				}
				if meta.PluginVersion == "" {
					meta.PluginVersion = strings.TrimSpace(md.Version)
				}
			}
		}
		return meta
	}
	switch strings.ToLower(strings.TrimSpace(channel.APIFormat)) {
	case "gemini":
		meta.ProviderID = "google-gemini-generate-content"
	case "openai":
		meta.ProviderID = "openai-chat-completions"
	default:
		meta.ProviderID = strings.TrimSpace(channel.APIFormat)
	}
	return meta
}

// ApplyChannelModelOutboundAuth 生成/代理出站鉴权：channel_models 有协议绑定时走注册表合同，否则回退渠道 apiFormat。
func (svc Service) ApplyChannelModelOutboundAuth(req *http.Request, channel channelsdto.ModelChannel, modelKey string) error {
	if req == nil {
		return nil
	}
	protocolID, release := channelssvc.BuildChannelModelProtocolBinding(svc.store, channel, modelKey)
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		channelssvc.SetModelChannelAuthHeader(req, channel)
		return nil
	}
	registry, err := svc.protocolRegistry()
	if err != nil {
		return err
	}
	selected, err := channelssvc.SelectModelRelease(registry, protocolID, release)
	if err != nil {
		return err
	}
	adapter, ok := selected.Registry.Resolve(protocolID)
	if !ok {
		return kernel.BadRequest("系统模型的请求协议不可用")
	}
	metadata := adapter.Metadata()
	if metadata.Execution == "declarative" && strings.TrimSpace(metadata.Auth.Type) != "" {
		if svc.deps.ApplyProtocolAuth != nil {
			return svc.deps.ApplyProtocolAuth(req, channelssvc.ProtocolChannelConfig{APIKey: channel.APIKey}, metadata.Auth)
		}
		return kernel.BadRequest("协议鉴权端口尚未接入")
	}
	channelssvc.ApplySystemProxyBuiltinAuth(req, channel.APIKey, channelsdto.ChannelInterfaceType(protocolID))
	return nil
}
