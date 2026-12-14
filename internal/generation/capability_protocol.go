package generation

import (
	"fmt"
	"strings"

	"mfncanvas/internal/model"
)

// DefaultModelCapabilityConfigForProtocol 仅供管理端「能力默认/模板」预填；运行时不得用它冒充存库合同。
func DefaultModelCapabilityConfigForProtocol(protocol, capability, modelKey string) *ModelCapabilityConfig {
	protocol = strings.TrimSpace(protocol)
	capability = strings.ToLower(strings.TrimSpace(capability))
	switch capability {
	case "video":
		video := defaultVideoCapability()
		applyExactVideoProtocolDefault(video, protocol)
		if preset := OfficialVideoPreset(protocol, modelKey); preset != nil {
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
	if model.IsWorkflowProviderProtocol(protocol) {
		if model.WorkflowProviderProtocolCapability(protocol) != capability {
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
		NormalizeLegacyImageResolutionConfig(protocol, parsed.Image)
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
