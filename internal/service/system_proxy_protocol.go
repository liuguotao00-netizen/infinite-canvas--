package service

// 出站鉴权合同：channel_models 绑定协议时按 Registry 声明鉴权；否则回退渠道目录 apiFormat。

import (
	"net/http"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

type SystemProxyContract struct {
	protocolID model.ChannelInterfaceType
	metadata   protocol.Metadata
}

func ResolveSystemProxyContract(protocolID model.ChannelInterfaceType, digest string) (SystemProxyContract, error) {
	contract := SystemProxyContract{protocolID: protocolID}
	if protocolID == "" {
		return contract, nil
	}
	registry, err := activeProtocolRegistry()
	if err != nil {
		return contract, err
	}
	release, err := selectModelRelease(registry, string(protocolID), digest)
	if err != nil {
		return contract, err
	}
	adapter, ok := release.Registry.Resolve(string(protocolID))
	if !ok {
		return contract, BadAuthRequest("系统模型的请求协议不可用")
	}
	contract.metadata = adapter.Metadata()
	return contract, nil
}

func (contract SystemProxyContract) ApplyAuth(req *http.Request, channel *model.ModelChannel) error {
	protocolID, metadata := contract.protocolID, contract.metadata
	if metadata.Execution == "declarative" && strings.TrimSpace(metadata.Auth.Type) != "" {
		config := protocolChannelConfig{APIKey: channel.APIKey, SecretKey: ""}
		return applyProtocolAuth(req, config, metadata.Auth)
	}
	applySystemProxyBuiltinAuth(req, channel.APIKey, protocolID)
	return nil
}

// ApplyChannelModelOutboundAuth 生成/代理出站鉴权：channel_models 有协议绑定时走 Registry 合同，否则用渠道目录 apiFormat。
func ApplyChannelModelOutboundAuth(req *http.Request, channel model.ModelChannel, modelKey string) error {
	if req == nil {
		return nil
	}
	protocolID, release := channelModelProtocolBinding(channel, modelKey)
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		SetModelChannelAuthHeader(req, channel)
		return nil
	}
	contract, err := ResolveSystemProxyContract(model.ChannelInterfaceType(protocolID), release)
	if err != nil {
		return err
	}
	ch := channel
	return contract.ApplyAuth(req, &ch)
}

func applySystemProxyBuiltinAuth(req *http.Request, apiKey string, protocolID model.ChannelInterfaceType) {
	switch protocolID {
	case model.ChannelInterfaceGeminiVeo, model.ChannelInterfaceGeminiImage:
		req.Header.Set("x-goog-api-key", apiKey)
	case model.ChannelInterfaceClaudeAPI:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
}
