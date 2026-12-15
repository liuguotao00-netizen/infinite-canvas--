package service

import (
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
)

// resolveStoredChannelModelCapability 按渠道模型钉扎的 ProtocolRelease 校验发行包后，再解析存库能力合同。
// 禁止用协议默认合同冒充运行时配置。
func resolveStoredChannelModelCapability(row model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
	protocol := strings.TrimSpace(row.Protocol)
	if protocol != "" && !model.IsWorkflowProviderProtocol(protocol) {
		registry, err := ProtocolRegistry()
		if err != nil {
			return nil, err
		}
		if _, err := selectModelRelease(registry, protocol, row.ProtocolRelease); err != nil {
			return nil, err
		}
	}
	identity := strings.TrimSpace(row.ProviderModelKey)
	if identity == "" {
		identity = strings.TrimSpace(row.ModelKey)
	}
	return generation.ResolveModelCapabilityConfigForProtocol(protocol, row.Capability, channelModelCapabilityJSON(row), identity)
}
