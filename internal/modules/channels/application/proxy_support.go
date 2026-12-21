package application

import (
	"net/http"
	"strings"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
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
		return settingsservice.BadRequest("系统模型的请求协议不可用")
	}
	metadata := adapter.Metadata()
	if metadata.Execution == "declarative" && strings.TrimSpace(metadata.Auth.Type) != "" {
		if svc.deps.ApplyProtocolAuth != nil {
			return svc.deps.ApplyProtocolAuth(req, channelssvc.ProtocolChannelConfig{APIKey: channel.APIKey}, metadata.Auth)
		}
		return settingsservice.BadRequest("协议鉴权端口尚未接入")
	}
	channelssvc.ApplySystemProxyBuiltinAuth(req, channel.APIKey, channelsdto.ChannelInterfaceType(protocolID))
	return nil
}
