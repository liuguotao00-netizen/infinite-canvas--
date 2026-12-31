package service

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

// BindDeclaredImageFields 把请求里协议声明的尺寸、分辨率写到任务字段上。
// 只认能力合同里的参数名，不把其他字段当成尺寸。
func imageProtocolParameters(items []ImageProtocolParameter) []protocol.ImageParameter {
	if items == nil {
		return nil
	}
	out := make([]protocol.ImageParameter, 0, len(items))
	for _, item := range items {
		parameterType := item.Type
		if parameterType == "" {
			parameterType = "string"
		}
		out = append(out, protocol.ImageParameter{
			Name: item.Name, Label: item.Label, Type: parameterType, Description: item.Description,
			Values: item.Values, Min: item.Min, Max: item.Max, Step: item.Step, MaxLength: item.MaxLength,
			Default: item.Default, Required: item.Required, Pricing: item.Pricing, Binding: item.Binding,
			Encoding: item.Encoding, Models: item.Models, Enabled: item.Enabled,
		})
	}
	return out
}

func declaredImageParameterValues(config map[string]any, parameters []protocol.ImageParameter) map[string]any {
	values := map[string]any{}
	for _, parameter := range parameters {
		if !parameter.IsEnabled() {
			continue
		}
		if value, exists := config[parameter.Name]; exists && value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
			values[parameter.Name] = value
		}
	}
	if extras, ok := config["imageParameters"].(map[string]any); ok {
		for name, value := range extras {
			values[name] = value
		}
	}
	if encoded, ok := config["imageParameters"].(string); ok && encoded != "" {
		var extras map[string]any
		if json.Unmarshal([]byte(encoded), &extras) == nil {
			for name, value := range extras {
				values[name] = value
			}
		}
	}
	return values
}

func resolveDeclaredImageParameterValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
	allowed := map[string]protocol.ImageParameter{}
	result := map[string]any{}
	for _, parameter := range parameters {
		if !parameter.IsEnabled() {
			continue
		}
		allowed[parameter.Name] = parameter
		if parameter.Default != nil {
			result[parameter.Name] = parameter.CanonicalValue(parameter.Default)
		}
	}
	for name, value := range values {
		parameter, ok := allowed[name]
		if !ok {
			return nil, fmt.Errorf("当前图片模型未启用参数：%s", name)
		}
		value = coerceImageParameterValue(parameter, value)
		if !parameter.Accepts(value) {
			return nil, fmt.Errorf("图片参数超出支持范围：%s", parameter.Label)
		}
		value = parameter.CanonicalValue(value)
		if value != nil && value != "" {
			result[name] = value
		}
	}
	for _, parameter := range parameters {
		if parameter.IsEnabled() && parameter.Required && (result[parameter.Name] == nil || result[parameter.Name] == "") {
			return nil, fmt.Errorf("请填写图片参数：%s", parameter.Label)
		}
	}
	return result, nil
}

func coerceImageParameterValue(parameter protocol.ImageParameter, value any) any {
	text, ok := value.(string)
	if !ok || parameter.Type == "string" {
		return value
	}
	switch parameter.Type {
	case "boolean":
		if parsed, err := strconv.ParseBool(text); err == nil {
			return parsed
		}
	case "number", "integer":
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return parsed
		}
	}
	return value
}

func activeImageSizePresets(image *ImageCapabilityConfig) []ImageSizePreset {
	if image == nil {
		return nil
	}
	if image.Parameters == nil || image.Resolution.Supported {
		return image.Size.Presets
	}
	declaresResolution := false
	for _, field := range image.Parameters {
		if field.Name == "imageResolution" && imageParameterEnabled(field) {
			declaresResolution = true
			break
		}
	}
	if !declaresResolution && image.Size.Parameter == "size" {
		return image.Size.Presets
	}
	tier, ok := singleImageSizeTier(image)
	if !ok {
		return nil
	}
	if tier == "" {
		return image.Size.Presets
	}
	result := make([]ImageSizePreset, 0, len(image.Size.Presets))
	for _, preset := range image.Size.Presets {
		if strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
			result = append(result, preset)
		}
	}
	return result
}

func singleImageSizeTier(image *ImageCapabilityConfig) (string, bool) {
	if image == nil {
		return "", false
	}
	if defaultTier := strings.TrimSpace(image.Size.DefaultTier); defaultTier != "" && !strings.EqualFold(defaultTier, "auto") && !strings.EqualFold(defaultTier, "any") {
		return defaultTier, true
	}
	for _, field := range image.Parameters {
		if field.Name == "imageResolution" && imageParameterEnabled(field) && field.Default != nil {
			text := strings.TrimSpace(fmt.Sprint(field.Default))
			if text != "" && !strings.EqualFold(text, "auto") && !strings.EqualFold(text, "any") {
				return text, true
			}
		}
	}
	defaultSize := strings.TrimSpace(image.Size.Default)
	if defaultSize != "" && !strings.EqualFold(defaultSize, "auto") {
		for _, preset := range image.Size.Presets {
			if strings.EqualFold(strings.TrimSpace(preset.Size), defaultSize) && strings.TrimSpace(preset.Tier) != "" {
				return strings.TrimSpace(preset.Tier), true
			}
		}
	}
	if len(image.Size.Presets) == 0 {
		return "", true
	}
	tier := strings.TrimSpace(image.Size.Presets[0].Tier)
	allSame := true
	has1K := false
	firstNonEmpty := ""
	for _, preset := range image.Size.Presets {
		pt := strings.TrimSpace(preset.Tier)
		if firstNonEmpty == "" && pt != "" {
			firstNonEmpty = pt
		}
		if strings.EqualFold(pt, "1k") {
			has1K = true
		}
		if !strings.EqualFold(pt, tier) {
			allSame = false
		}
	}
	if allSame {
		return tier, true
	}
	// 模型未启用独立 imageResolution 参数但预设含多档位（如 1k/2k/4k）且 Default 为 auto 或比例时，
	// 优先激活 1k 默认档位（若无 1k 则回退首个非空档位），绝不将合法 Presets 清空为 nil。
	if has1K {
		return "1k", true
	}
	if firstNonEmpty != "" {
		return firstNonEmpty, true
	}
	return "", false
}

func singlePresetTier(presets []ImageSizePreset) string {
	if len(presets) == 0 {
		return ""
	}
	tier := strings.TrimSpace(presets[0].Tier)
	for _, preset := range presets[1:] {
		if !strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
			return ""
		}
	}
	return tier
}

func imageParameterEnabled(field ImageProtocolParameter) bool {
	return field.Enabled == nil || *field.Enabled
}

func stringParameter(values map[string]any, key string) (string, bool) {
	raw, ok := values[key]
	if !ok || raw == nil {
		return "", false
	}
	switch value := raw.(type) {
	case string:
		text := strings.TrimSpace(value)
		return text, text != ""
	default:
		text := strings.TrimSpace(fmt.Sprint(value))
		return text, text != "" && text != "<nil>"
	}
}

// ResolveImageTaskSizeForContract 供准入阶段把比例/分辨率换算为出站像素。
func ResolveImageTaskSizeForContract(image *ImageCapabilityConfig, protocolID, size, quality string) string {
	return resolveImageTaskSize(image, protocolID, size, quality)
}

// ImageSizeRatioForContract 把像素尺寸反查为声明比例。
func ImageSizeRatioForContract(image *ImageCapabilityConfig, size, quality string) string {
	return imageSizeRatioForDeclaredPreset(image, size, quality)
}

// ImageSizePixelOutboundForContract 判断图片是否按像素出站。
func ImageSizePixelOutboundForContract(image *ImageCapabilityConfig, protocolID string) bool {
	return imageSizePixelOutbound(image, protocolID)
}
