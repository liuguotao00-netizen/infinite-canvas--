package generation

import (
	"encoding/json"
	"strconv"
	"strings"
)

// DecodeModelCapabilityConfig 解析渠道模型上的 capabilityConfig JSON。
func DecodeModelCapabilityConfig(raw []byte) (*ModelCapabilityConfig, error) {
	raw = []byte(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return nil, nil
	}
	var value ModelCapabilityConfig
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return &value, nil
}

// DefaultModelCapabilityConfig 按能力类型给出通用默认合同；缺存库配置时使用。
func DefaultModelCapabilityConfig(capability string) *ModelCapabilityConfig {
	capability = strings.ToLower(strings.TrimSpace(capability))
	switch capability {
	case "image":
		return &ModelCapabilityConfig{
			Version: 1,
			Image: &ImageCapabilityConfig{
				References: ImageReferenceConfig{PromptMaxChars: 4000, MaxImages: 4, MaxImageBytes: 10 * 1024 * 1024},
				Size:       ImageSizeConfig{Parameter: "size", Values: []string{"1:1", "16:9", "9:16"}, Default: "1:1", AllowCustom: true},
				Quality:    ImageQualityConfig{Supported: true, Values: []string{"auto", "low", "medium", "high"}, Default: "auto"},
				MaxOutputs: 4,
			},
		}
	case "video":
		return &ModelCapabilityConfig{
			Version: 1,
			Video: &VideoCapabilityConfig{
				References:        VideoReferenceConfig{PromptMaxChars: 8000, MaxImages: 1, MaxVideos: 1},
				Duration:          VideoDurationConfig{Values: []int{5, 10}, Default: 5},
				Resolutions:       []string{"720p", "1080p"},
				DefaultResolution: "720p",
				Ratios:            []string{"16:9", "9:16"},
				DefaultRatio:      "16:9",
			},
		}
	case "text":
		return &ModelCapabilityConfig{
			Version: 1,
			Text: &TextCapabilityConfig{
				References: TextReferenceConfig{PromptMaxChars: 32000},
			},
		}
	default:
		return &ModelCapabilityConfig{Version: 1}
	}
}

// ResolveModelCapabilityConfig 只接受存库配置；text/image/video 空 raw 失败。
func ResolveModelCapabilityConfig(capability string, raw []byte) (*ModelCapabilityConfig, error) {
	return ResolveModelCapabilityConfigForProtocol("", capability, raw, "")
}

// AttachCapabilityToInput 把能力合同挂到 Input，并补齐请求里缺省的尺寸/时长/分辨率。
func AttachCapabilityToInput(input *Input, profile *ModelCapabilityConfig) {
	if input == nil || profile == nil {
		return
	}
	input.Config.CapabilityConfig = profile
	if profile.Image != nil {
		input.ImageCapability = profile.Image
		if strings.TrimSpace(input.Config.Size) == "" && strings.TrimSpace(profile.Image.Size.Default) != "" {
			input.Config.Size = strings.TrimSpace(profile.Image.Size.Default)
		}
		if strings.TrimSpace(input.Config.Quality) == "" && profile.Image.Quality.Supported && strings.TrimSpace(profile.Image.Quality.Default) != "" {
			input.Config.Quality = strings.TrimSpace(profile.Image.Quality.Default)
		}
		if strings.TrimSpace(input.Config.Count) == "" && profile.Image.MaxOutputs > 0 {
			input.Config.Count = "1"
		}
	}
	if profile.Video != nil {
		input.VideoCapability = profile.Video
		if strings.TrimSpace(input.Config.VideoSeconds) == "" && profile.Video.Duration.Default > 0 {
			input.Config.VideoSeconds = strconv.Itoa(profile.Video.Duration.Default)
		}
		if strings.TrimSpace(input.Config.VQuality) == "" && strings.TrimSpace(profile.Video.DefaultResolution) != "" {
			input.Config.VQuality = strings.TrimSpace(profile.Video.DefaultResolution)
		}
		if strings.TrimSpace(input.Config.Size) == "" && strings.TrimSpace(profile.Video.DefaultRatio) != "" {
			input.Config.Size = strings.TrimSpace(profile.Video.DefaultRatio)
		}
	}
	if profile.Text != nil && profile.Text.MaxOutputTokens > 0 && input.MaxOutputTokens <= 0 {
		input.MaxOutputTokens = profile.Text.MaxOutputTokens
	}
}

// ImageMaxOutputs 返回图片能力声明的最大输出张数；未声明返回 0。
func ImageMaxOutputs(profile *ModelCapabilityConfig) int {
	if profile == nil || profile.Image == nil {
		return 0
	}
	return profile.Image.MaxOutputs
}
