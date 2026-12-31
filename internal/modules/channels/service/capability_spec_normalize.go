// 模型能力规格（CapabilitySpec）的解码、规范化与匹配。
//
// 一次生成请求先被归一成 ModelRequestIntent（模式、尺寸、时长、参考图数量等），
// 再逐个路由比对能力规格：输入约束（参考图/视频/音频数量）与选项约束（尺寸、比例、质量）
// 都满足才算可用。这里是纯函数，不读数据库。

package service

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"mfncanvas/internal/shared/billingrules"
)

// inactiveCapabilityOptionValue 判断取值是否表示“未请求该参数”。
// 空值和图片质量/分辨率的 auto/any 不构成请求；其他非空字符串、true、非零数字仍视为真实要求。
func InactiveCapabilityOptionValue(name string, value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case bool:
		return !typed
	case string:
		normalized := strings.TrimSpace(typed)
		if normalized == "" {
			return true
		}
		return (name == "quality" || name == "imageResolution") && (strings.EqualFold(normalized, "auto") || strings.EqualFold(normalized, "any"))
	case float64:
		return typed == 0
	case float32:
		return typed == 0
	case int:
		return typed == 0
	case int64:
		return typed == 0
	}
	return false
}

func CapabilityInputLabel(name string) string {
	switch NormalizeCapabilityValue(name) {
	case "image":
		return "参考图片"
	case "video":
		return "参考视频"
	case "audio":
		return "参考音频"
	case "mask":
		return "蒙版"
	default:
		return name
	}
}

func CapabilityOptionLabel(name string) string {
	switch strings.TrimSpace(name) {
	case "size":
		return "画面尺寸"
	case "quality":
		return "生成质量"
	case "imageResolution":
		return "图片分辨率"
	case "transparentBackground":
		return "透明背景"
	case "count":
		return "输出数量"
	case "videoSeconds":
		return "视频时长"
	case "vquality":
		return "输出分辨率"
	case "thinkingLevel":
		return "思维模式"
	case "videoGenerateAudio":
		return "同步音频"
	case "videoWatermark":
		return "水印设置"
	case "videoPromptExtend":
		return "智能改写提示词"
	case "videoOutputFormat":
		return "输出格式"
	case "videoCameraFixed":
		return "固定机位"
	case "videoReturnLastFrame":
		return "返回尾帧"
	case "audioVoice":
		return "音色"
	case "audioFormat":
		return "音频格式"
	case "audioSpeed":
		return "语速"
	case "audioInstructions":
		return "朗读指令"
	default:
		return name
	}
}

func MatchOptionConstraint(name string, constraint OptionConstraint, value any) bool {
	if len(constraint.Values) > 0 {
		for _, candidate := range constraint.Values {
			if NormalizedScalar(candidate) == "*" {
				return true
			}
			if capabilityOptionValuesEqual(name, candidate, value) {
				return true
			}
		}
		return false
	}
	number, ok := NumericScalar(value)
	if !ok {
		return false
	}
	if constraint.Min != nil && number < *constraint.Min {
		return false
	}
	if constraint.Max != nil && number > *constraint.Max {
		return false
	}
	if constraint.Step != nil && constraint.Min != nil {
		steps := (number - *constraint.Min) / *constraint.Step
		return math.Abs(steps-math.Round(steps)) < 1e-9
	}
	return true
}

func capabilityOptionValuesEqual(name string, candidate any, value any) bool {
	left := NormalizedScalar(candidate)
	right := NormalizedScalar(value)
	if strings.TrimSpace(name) == "vquality" {
		// 使用唯一单源分辨率规范比较，防止 "4kp" 被错误截掉后缀误判等于 "4k"。
		leftCanon := billingrules.CanonicalVideoResolution(left)
		rightCanon := billingrules.CanonicalVideoResolution(right)
		if leftCanon != "" && rightCanon != "" {
			return strings.EqualFold(leftCanon, rightCanon)
		}
	}
	return left == right
}

func NormalizedScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return NormalizeCapabilityValue(typed)
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		encoded, _ := json.Marshal(value)
		return string(encoded)
	}
}

func NumericScalar(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func ContainsNormalized(values []string, expected string) bool {
	for _, value := range values {
		if NormalizeCapabilityValue(value) == expected {
			return true
		}
	}
	return false
}

func NormalizeCapabilityValue(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func CanonicalModelOptionName(_, value string) string {
	return strings.TrimSpace(value)
}

func IsCapabilityOptionFor(capability string, name string) bool {
	switch NormalizeCapability(capability) {
	case "image":
		return name == "size" || name == "quality" || name == "imageResolution" || name == "transparentBackground" || name == "count"
	case "video":
		return name == "size" || name == "videoSeconds" || name == "vquality" || name == "videoGenerateAudio" || name == "videoWatermark" || name == "videoPromptExtend" || name == "videoOutputFormat" || name == "videoCameraFixed" || name == "videoReturnLastFrame" || name == "fpsBand"
	case "audio":
		return name == "audioVoice" || name == "audioFormat" || name == "audioSpeed" || name == "audioInstructions"
	case "text":
		// systemPrompt 是请求内容，不是供应线路能力维度，不能参与路由匹配；thinkingLevel 是文本思考深度能力维度。
		return name == "thinkingLevel"
	default:
		return false
	}
}

func IsProviderCapabilityOption(name string) bool {
	return IsCapabilityOptionFor("image", name) || IsCapabilityOptionFor("video", name) || IsCapabilityOptionFor("audio", name) || IsCapabilityOptionFor("text", name)
}

// ResolveModelRequestIntent 合并默认项并执行单源图片尺寸归一化。
func ResolveModelRequestIntent(spec CapabilitySpec, intent ModelRequestIntent, defaults map[string]any) ModelRequestIntent {
	intent.Options = MergeIntentDefaults(intent.Options, defaults)
	return NormalizeImageSizeIntent(spec, intent)
}

// ResolveImagePresetForIntent 是图片比例与分辨率档位解析的唯一权威实现，供选路归一化与能力匹配共用：
//   - 当 spec.ImageSize.Parameter == "size"（像素出站）且输入为比例（如 "16:9"）时：
//     按 imageResolution（忽略 auto/any）→ 无参数模式下的 quality 档位 → 默认档位（ImageParameters 默认值 → DefaultTier → 1k）
//     查找声明预设，必要时退回空档位或唯一满足 size 约束的像素预设；
//   - 当输入为像素值或比例出站（aspect_ratio）时，按显式档位精确匹配对应预设，绝不跨档改写。
func ResolveImagePresetForIntent(spec CapabilitySpec, sizeValue string, options map[string]any) (ImageSizePreset, bool) {
	if spec.ImageSize == nil || len(spec.ImageSize.Presets) == 0 {
		return ImageSizePreset{}, false
	}
	trimmedValue := strings.TrimSpace(sizeValue)
	if trimmedValue == "" || strings.EqualFold(trimmedValue, "auto") {
		return ImageSizePreset{}, false
	}
	tier := presetTierOptionText(options["imageResolution"])
	if strings.EqualFold(tier, "auto") || strings.EqualFold(tier, "any") {
		tier = ""
	}
	if spec.ImageSize.Parameter == "size" && strings.Contains(trimmedValue, ":") {
		if tier == "" && spec.ImageParameters == nil {
			tier = declaredImageResolutionTier(presetTierOptionText(options["quality"]))
		}
		if tier == "" {
			tier = defaultCapabilityImageResolutionTier(spec)
		}
		preset, matched := DeclaredImageSizePreset(spec.ImageSize.Presets, trimmedValue, tier, "")
		if !matched && allPresetsEmptyTier(spec.ImageSize.Presets) {
			preset, matched = DeclaredImageSizePreset(spec.ImageSize.Presets, trimmedValue, "", "")
		}
		if sizeConstraint, hasConstraint := spec.Options["size"]; hasConstraint && len(sizeConstraint.Values) > 0 {
			if !matched || !MatchOptionConstraint("size", sizeConstraint, strings.TrimSpace(preset.Size)) {
				if uniquePreset, uniqueOK := uniqueAllowedPixelPresetForRatio(spec.ImageSize.Presets, trimmedValue, sizeConstraint); uniqueOK {
					preset, matched = uniquePreset, true
				}
			}
		}
		return preset, matched
	}

	if _, hasIndependentResolution := spec.Options["imageResolution"]; hasIndependentResolution {
		if tier == "" {
			return ImageSizePreset{}, false
		}
	} else if spec.ImageParameters == nil {
		tier = presetTierOptionText(options["quality"])
	}
	return DeclaredImageSizePreset(spec.ImageSize.Presets, trimmedValue, tier, "")
}

// CapabilityImageSizePresetMatches 复用 ResolveImagePresetForIntent 判定公共图片尺寸意图是否命中模型声明预设。
func CapabilityImageSizePresetMatches(spec CapabilitySpec, value any, options map[string]any) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	_, matched := ResolveImagePresetForIntent(spec, text, options)
	return matched
}

// NormalizeImageSizeIntent 按模型 CapabilitySpec 的尺寸预设表对图片尺寸执行单源归一化。
func NormalizeImageSizeIntent(spec CapabilitySpec, intent ModelRequestIntent) ModelRequestIntent {
	if NormalizeCapability(intent.Capability) != "image" || spec.ImageSize == nil || intent.Options == nil {
		return intent
	}
	value, ok := intent.Options["size"].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return intent
	}
	preset, matched := ResolveImagePresetForIntent(spec, value, intent.Options)
	if !matched {
		return intent
	}
	if spec.ImageSize.Parameter == "size" {
		return withNormalizedIntentSize(intent, strings.TrimSpace(preset.Size))
	}
	return withNormalizedIntentSize(intent, strings.TrimSpace(preset.Ratio))
}

func defaultCapabilityImageResolutionTier(spec CapabilitySpec) string {
	for _, p := range spec.ImageParameters {
		if p.Name == "imageResolution" && p.IsEnabled() && p.Default != nil {
			text := presetTierOptionText(p.Default)
			if text != "" && !strings.EqualFold(text, "auto") && !strings.EqualFold(text, "any") {
				return text
			}
		}
	}
	if spec.ImageSize != nil {
		if text := strings.TrimSpace(spec.ImageSize.DefaultTier); text != "" && !strings.EqualFold(text, "auto") && !strings.EqualFold(text, "any") {
			return text
		}
	}
	return "1k"
}

func allPresetsEmptyTier(presets []ImageSizePreset) bool {
	if len(presets) == 0 {
		return false
	}
	for _, preset := range presets {
		if strings.TrimSpace(preset.Tier) != "" {
			return false
		}
	}
	return true
}

func uniqueAllowedPixelPresetForRatio(presets []ImageSizePreset, ratioValue string, constraint OptionConstraint) (ImageSizePreset, bool) {
	canonicalRatio := normalizeDeclaredImageRatio(ratioValue)
	if canonicalRatio == "" {
		return ImageSizePreset{}, false
	}
	var matched ImageSizePreset
	found := false
	for _, preset := range presets {
		if normalizeDeclaredImageRatio(preset.Ratio) != canonicalRatio {
			continue
		}
		px := strings.TrimSpace(preset.Size)
		if px == "" || !MatchOptionConstraint("size", constraint, px) {
			continue
		}
		if found && !strings.EqualFold(strings.TrimSpace(matched.Size), px) {
			return ImageSizePreset{}, false
		}
		matched = preset
		found = true
	}
	return matched, found
}

func withNormalizedIntentSize(intent ModelRequestIntent, size string) ModelRequestIntent {
	options := make(map[string]any, len(intent.Options))
	for key, option := range intent.Options {
		options[key] = option
	}
	options["size"] = size
	intent.Options = options
	return intent
}

func presetTierOptionText(value any) string {
	if value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
