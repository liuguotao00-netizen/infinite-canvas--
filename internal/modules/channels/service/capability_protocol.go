package service

import (
	"errors"
	"fmt"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/shared/protocol"
	"strings"
)

// DefaultModelCapabilityConfigForProtocol 仅供管理端「能力默认/模板」预填；运行时不得用它冒充存库合同。
// 未注入 Catalog 时会即时解析一次预设表；生产路径应使用 WithCatalog 版本。
func DefaultModelCapabilityConfigForProtocol(protocol, capability, modelKey string) *ModelCapabilityConfig {
	return DefaultModelCapabilityConfigForProtocolWithCatalog(nil, protocol, capability, modelKey)
}

// DefaultModelCapabilityConfigForProtocolWithCatalog 使用 bootstrap 注入的预设 Catalog 生成默认能力合同。
func DefaultModelCapabilityConfigForProtocolWithCatalog(catalog *PresetCatalog, protocol, capability, modelKey string) *ModelCapabilityConfig {
	protocol = strings.TrimSpace(protocol)
	capability = strings.ToLower(strings.TrimSpace(capability))
	switch capability {
	case "video":
		video := defaultVideoCapability()
		applyExactVideoProtocolDefault(video, protocol)
		if catalog == nil {
			parsed, err := NewPresetCatalog()
			if err != nil {
				panic(err)
			}
			catalog = parsed
		}
		if preset := catalog.Lookup(protocol, modelKey); preset != nil {
			video = preset
		}
		NormalizeVideoCapabilityContract(video)
		return &ModelCapabilityConfig{Version: 1, Video: video}
	case "image":
		return &ModelCapabilityConfig{Version: 1, Image: DefaultImageCapabilityConfig(protocol, modelKey)}
	case "text":
		streaming := true
		return &ModelCapabilityConfig{
			Version: 1,
			Text: &TextCapabilityConfig{
				Streaming:           &streaming,
				ContextWindowTokens: 128000,
				MaxOutputTokens:     16384,
				References:          TextReferenceConfig{PromptMaxChars: 32000},
			},
		}
	case "audio":
		return nil
	default:
		return DefaultModelCapabilityConfig(capability)
	}
}

// ResolveModelCapabilityConfigForProtocol 只接受存库合同；text/image/video 空 raw 直接失败，禁止协议默认兜底。
func ResolveModelCapabilityConfigForProtocol(protocol, capability string, raw []byte, modelKey string) (*ModelCapabilityConfig, error) {
	capability = strings.ToLower(strings.TrimSpace(capability))
	if channelsdto.IsWorkflowProviderProtocol(protocol) {
		if channelsdto.WorkflowProviderProtocolCapability(protocol) != capability {
			return nil, fmt.Errorf("工作流协议与能力不匹配")
		}
		parsed, err := DecodeModelCapabilityConfig(raw)
		if err != nil {
			return nil, err
		}
		if parsed == nil || parsed.Workflow == nil {
			return nil, fmt.Errorf("模型未配置工作流合同")
		}
		kind := strings.ToLower(strings.TrimSpace(parsed.Workflow.Kind))
		if kind != "workflow" && kind != "app" {
			return nil, fmt.Errorf("工作流类型无效")
		}
		if strings.TrimSpace(modelKey) == "" {
			return nil, fmt.Errorf("工作流标识缺失")
		}
		parsed.Workflow.Kind = kind
		return parsed, nil
	}
	if capability == "audio" {
		return nil, nil
	}
	parsed, err := DecodeModelCapabilityConfig(raw)
	if err != nil {
		return nil, err
	}
	if parsed == nil {
		return nil, fmt.Errorf("模型未配置能力合同")
	}
	switch capability {
	case "text":
		if parsed.Text == nil {
			return nil, fmt.Errorf("请配置文本模型能力参数")
		}
	case "image":
		if parsed.Image == nil {
			return nil, fmt.Errorf("请配置图片模型能力参数")
		}
	case "video":
		if parsed.Video == nil {
			return nil, fmt.Errorf("请配置视频模型能力参数")
		}
		// 根治半截存库合同：解析后整包规范化 duration/operations，再校验。
		NormalizeVideoCapabilityContract(parsed.Video)
		if err := ValidateVideoCapabilityConfig(parsed.Video); err != nil {
			return nil, err
		}
	}
	return parsed, nil
}

// IsDeclarativeProtocolInRegistry 是判定协议是否为已安装声明式执行协议的唯一权威实现。
func IsDeclarativeProtocolInRegistry(registry *protocol.Registry, protocolID string) bool {
	protocolID = strings.TrimSpace(protocolID)
	if registry == nil || protocolID == "" {
		return false
	}
	adapter, ok := registry.Resolve(protocolID)
	return ok && adapter.Metadata().Execution == "declarative"
}

// ResolveStoredChannelModelCapabilityWithRegistry 按渠道模型钉扎发行版校验并解析存库能力合同的唯一权威实现。
func ResolveStoredChannelModelCapabilityWithRegistry(registry *protocol.Registry, row channelsdto.ChannelModel) (*ModelCapabilityConfig, error) {
	protocolID := strings.TrimSpace(row.Protocol)
	if protocolID != "" && !channelsdto.IsWorkflowProviderProtocol(protocolID) {
		if registry == nil {
			return nil, errors.New("协议注册表不可用")
		}
		if _, err := SelectModelRelease(registry, protocolID, row.ProtocolRelease); err != nil {
			return nil, err
		}
	}
	identity := strings.TrimSpace(row.ProviderModelKey)
	if identity == "" {
		identity = strings.TrimSpace(row.ModelKey)
	}
	return ResolveModelCapabilityConfigForProtocol(protocolID, row.Capability, []byte(row.CapabilityConfigJSON), identity)
}
