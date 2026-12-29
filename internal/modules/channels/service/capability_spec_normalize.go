// 模型能力规格（CapabilitySpec）的解码、规范化与匹配。
//
// 一次生成请求先被归一成 ModelRequestIntent（模式、尺寸、时长、参考图数量等），
// 再逐个路由比对能力规格：输入约束（参考图/视频/音频数量）与选项约束（尺寸、比例、质量）
// 都满足才算可用。这里是纯函数，不读数据库。

package service

import (
	"encoding/json"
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
		return name == "size" || name == "videoSeconds" || name == "vquality" || name == "videoGenerateAudio" || name == "videoWatermark" || name == "fpsBand"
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
