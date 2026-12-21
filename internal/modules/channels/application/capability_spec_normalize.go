// 模型能力规格（CapabilitySpec）的解码、规范化与匹配。
//
// 一次生成请求先被归一成 ModelRequestIntent（模式、尺寸、时长、参考图数量等），
// 再逐个路由比对能力规格：输入约束（参考图/视频/音频数量）与选项约束（尺寸、比例、质量）
// 都满足才算可用。这里是纯函数，不读数据库。

package application

import (
	"strings"

	"fmt"
	channelsservice "mfncanvas/internal/modules/channels/service"
)

func ResolveModelRequestIntent(spec channelsservice.CapabilitySpec, intent channelsservice.ModelRequestIntent, defaults map[string]any) channelsservice.ModelRequestIntent {
	intent.Options = channelsservice.MergeIntentDefaults(intent.Options, defaults)
	return NormalizeImageSizeIntent(spec, intent)
}

func NormalizeImageSizeIntent(spec channelsservice.CapabilitySpec, intent channelsservice.ModelRequestIntent) channelsservice.ModelRequestIntent {
	if channelsservice.NormalizeCapability(intent.Capability) != "image" || spec.ImageSize == nil || intent.Options == nil {
		return intent
	}
	value, ok := intent.Options["size"].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return intent
	}
	tier := presetTierText(intent.Options["imageResolution"])
	if _, hasIndependentResolution := spec.Options["imageResolution"]; hasIndependentResolution {
		if strings.EqualFold(tier, "auto") || strings.EqualFold(tier, "any") {
			tier = ""
		}
		if tier == "" {
			return intent
		}
	} else if spec.ImageParameters == nil {
		tier = presetTierText(intent.Options["quality"])
	}
	preset, ok := channelsservice.DeclaredImageSizePreset(spec.ImageSize.Presets, value, tier, "")
	if !ok {
		return intent
	}
	options := make(map[string]any, len(intent.Options))
	for key, option := range intent.Options {
		options[key] = option
	}
	if spec.ImageSize.Parameter == "size" {
		options["size"] = strings.TrimSpace(preset.Size)
	} else {
		// Equivalent ratios may match, but providers validate declared enum text
		// (for example 21:9, not its reduced numeric representation 7:3).
		options["size"] = strings.TrimSpace(preset.Ratio)
	}
	intent.Options = options
	return intent
}

// capabilityImageSizePresetMatches lets routing compare the public image-size
// intent with either route encoding. Only an explicit tier + preset mapping is
// an alias; numeric similarity is never inferred.
func capabilityImageSizePresetMatches(spec channelsservice.CapabilitySpec, value any, options map[string]any) bool {
	size := spec.ImageSize
	if size == nil || len(size.Presets) == 0 {
		return false
	}
	text, ok := value.(string)
	if !ok {
		return false
	}
	var tier any
	if spec.ImageParameters == nil {
		tier = options["quality"]
	}
	if _, independent := spec.Options["imageResolution"]; independent {
		resolution := presetTierText(options["imageResolution"])
		if resolution == "" || strings.EqualFold(resolution, "auto") || strings.EqualFold(resolution, "any") {
			return false
		}
		tier = resolution
	}
	_, matched := channelsservice.DeclaredImageSizePreset(size.Presets, text, presetTierText(tier), "")
	return matched
}

// 空值不指定图像分档，保留数字档位的文本语义。
func presetTierText(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
