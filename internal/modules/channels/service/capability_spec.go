// 模型能力规格（CapabilitySpec）的解码、规范化与匹配。
//
// 一次生成请求先被归一成 ModelRequestIntent（模式、尺寸、时长、参考图数量等），
// 再逐个路由比对能力规格：输入约束（参考图/视频/音频数量）与选项约束（尺寸、比例、质量）
// 都满足才算可用。这里是纯函数，不读数据库。

package service

import (
	"encoding/json"
	"fmt"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"strconv"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

type CapabilityImageSizePreset = ImageSizePreset

type CapabilityImageSize struct {
	Parameter   string                      `json:"parameter,omitempty"`
	AllowCustom bool                        `json:"allowCustom,omitempty"`
	Presets     []CapabilityImageSizePreset `json:"presets,omitempty"`
}

type CapabilitySpec struct {
	ImageParameters []protocol.ImageParameter   `json:"imageParameters"`
	Version         int                         `json:"version"`
	Capability      string                      `json:"capability"`
	Operations      []string                    `json:"operations,omitempty"`
	Inputs          map[string]InputConstraint  `json:"inputs,omitempty"`
	Options         map[string]OptionConstraint `json:"options,omitempty"`
	ImageSize       *CapabilityImageSize        `json:"imageSize,omitempty"`
}

type InputConstraint struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type OptionConstraint struct {
	Values []any    `json:"values,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Step   *float64 `json:"step,omitempty"`
}

// ModelRequestIntentFromTaskInput 从统一任务输入推导路由意图；它只统计实际输入和显式参数，不假设任何固定图片数或视频时长。
// ModelRequestIntent 定义在 channel_model_quote.go，报价与能力匹配共用同一结构。
func ModelRequestIntentFromTaskInput(input map[string]any, taskType string, operation string) ModelRequestIntent {
	capability := NormalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = CapabilityFromTaskType(taskType)
	}
	intent := ModelRequestIntent{Capability: capability, Operation: strings.TrimSpace(operation), Inputs: map[string]int{}, Options: map[string]any{}}
	for inputType, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if values, ok := input[key].([]any); ok {
			intent.Inputs[inputType] = len(values)
		}
	}
	if mask, exists := input["mask"]; exists && mask != nil {
		intent.Inputs["mask"] = 1
	}
	explicitOptions := false
	if options, ok := input["capabilityOptions"].(map[string]any); ok {
		explicitOptions = true
		for key, value := range options {
			name := CanonicalModelOptionName(capability, key)
			// auto/any 表示调用方不指定质量或图片分辨率；不能把它当作模型必须声明的
			// 枚举值，否则未列出 auto 的模型会被错误判定为参数不支持。
			if name == "quality" || name == "imageResolution" {
				if normalized, ok := value.(string); ok && (strings.EqualFold(strings.TrimSpace(normalized), "auto") || strings.EqualFold(strings.TrimSpace(normalized), "any")) {
					continue
				}
			}
			if capability == "image" {
				intent.Options[name] = value
			} else {
				intent.Options[name] = normalizeModelRequestOption(name, value)
			}
		}
	}
	if config, ok := input["config"].(map[string]any); ok && !explicitOptions {
		if capability == "image" {
			if parameters, ok := config["imageParameters"].(map[string]any); ok {
				for name, value := range parameters {
					intent.Options[name] = value
				}
				return intent
			}
		}
		for key, value := range config {
			switch key {
			case "channelId", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":
				continue
			default:
				canonical := strings.TrimSpace(key)
				if IsCapabilityOptionFor(capability, canonical) && value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
					intent.Options[canonical] = normalizeModelRequestOption(canonical, value)
				}
			}
		}
	}
	return intent
}

func normalizeModelRequestOption(name string, value any) any {
	canonicalName := strings.TrimSpace(name)
	if canonicalName == "quality" || canonicalName == "size" || canonicalName == "imageResolution" {
		if text, ok := value.(string); ok {
			return strings.ToLower(strings.TrimSpace(text))
		}
		return value
	}
	if canonicalName != "vquality" {
		return value
	}
	resolution, ok := value.(string)
	if !ok {
		return value
	}
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "low", "480", "480p":
		return "480p"
	case "720", "720p":
		return "720p"
	case "1080", "1080p":
		return "1080p"
	case "2k", "1440", "1440p":
		return "1440p"
	case "4k", "2160", "2160p":
		return "2160p"
	default:
		// Providers expose additional resolutions such as 768P and 960P.
		// Canonicalize numeric P values generically so billing selectors match
		// regardless of whether the client sends "960" or "960P".
		pixels := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(resolution)), "p")
		if numeric, err := strconv.Atoi(pixels); err == nil && numeric > 0 {
			return strconv.Itoa(numeric) + "p"
		}
		return value
	}
}

type CapabilityIssue struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Reason  string `json:"reason"`
	Allowed any    `json:"allowed,omitempty"`
}

type CapabilityMatch struct {
	Matched bool              `json:"matched"`
	Reasons []string          `json:"reasons,omitempty"`
	Issues  []CapabilityIssue `json:"issues,omitempty"`
}

func DecodeCapabilitySpec(raw string) (CapabilitySpec, error) {
	var spec CapabilitySpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return spec, settingssvc.BadRequest("能力配置不是有效 JSON")
	}
	normalized, err := NormalizeCapabilitySpec(spec)
	if err != nil {
		return spec, err
	}
	return normalized, nil
}

func NormalizeCapabilitySpec(spec CapabilitySpec) (CapabilitySpec, error) {
	spec.Capability = NormalizeCapability(spec.Capability)
	if spec.Version != 1 {
		return spec, settingssvc.BadRequest("能力配置 version 必须为 1")
	}
	if spec.Capability == "" {
		return spec, settingssvc.BadRequest("能力配置必须声明 capability")
	}
	operations := make([]string, 0, len(spec.Operations))
	seenOperations := make(map[string]bool, len(spec.Operations))
	for _, operation := range spec.Operations {
		normalized := NormalizeCapabilityValue(operation)
		if normalized != "" && !seenOperations[normalized] {
			seenOperations[normalized] = true
			operations = append(operations, normalized)
		}
	}
	spec.Operations = operations
	normalizedInputs := make(map[string]InputConstraint, len(spec.Inputs))
	for rawName, constraint := range spec.Inputs {
		name := NormalizeCapabilityValue(rawName)
		if name == "" || constraint.Min < 0 || constraint.Max < constraint.Min {
			return spec, settingssvc.BadRequest("输入能力范围无效")
		}
		if _, exists := normalizedInputs[name]; exists {
			return spec, settingssvc.BadRequest("输入能力存在重复名称：" + name)
		}
		normalizedInputs[name] = constraint
	}
	spec.Inputs = normalizedInputs
	normalizedOptions := make(map[string]OptionConstraint, len(spec.Options))
	for rawName, constraint := range spec.Options {
		name := CanonicalModelOptionName(spec.Capability, rawName)
		if strings.TrimSpace(name) == "" {
			return spec, settingssvc.BadRequest("能力参数名称不能为空")
		}
		if _, exists := normalizedOptions[name]; exists {
			return spec, settingssvc.BadRequest("能力参数存在重复别名：" + name)
		}
		hasValues := len(constraint.Values) > 0
		hasRange := constraint.Min != nil || constraint.Max != nil || constraint.Step != nil
		if !hasValues && !hasRange {
			return spec, settingssvc.BadRequest("能力参数必须声明 values 或数值范围")
		}
		if hasValues && hasRange {
			return spec, settingssvc.BadRequest("能力参数不能同时声明 values 和数值范围")
		}
		if hasRange && (constraint.Min == nil || constraint.Max == nil) {
			return spec, settingssvc.BadRequest("数值范围必须同时声明 min 和 max")
		}
		if constraint.Min != nil && constraint.Max != nil && *constraint.Max < *constraint.Min {
			return spec, settingssvc.BadRequest("能力参数数值范围无效")
		}
		if constraint.Step != nil && *constraint.Step <= 0 {
			return spec, settingssvc.BadRequest("能力参数 step 必须大于 0")
		}
		normalizedOptions[name] = constraint
	}
	spec.Options = normalizedOptions
	if spec.Capability == "image" && spec.ImageParameters != nil {
		if err := protocol.ValidateImageParameters(spec.ImageParameters); err != nil {
			return spec, settingssvc.BadRequest(err.Error())
		}
	}
	return spec, nil
}

func decodeLogicalDefaults(raw string, spec CapabilitySpec) (map[string]any, error) {
	defaults := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return nil, err
	}
	if spec.Capability == "image" && spec.ImageParameters != nil {
		current := imageParameterDefaults(spec.ImageParameters)
		for _, p := range spec.ImageParameters {
			if value, ok := defaults[p.Name]; ok && p.IsEnabled() && p.Accepts(imageParameterValue(p, value)) {
				current[p.Name] = imageParameterValue(p, value)
			}
		}
		defaults = current
	}
	return NormalizeLogicalDefaults(spec, defaults)
}

func OptionConstraintAllowed(constraint OptionConstraint) any {
	if len(constraint.Values) > 0 {
		return append([]any(nil), constraint.Values...)
	}
	if constraint.Min != nil || constraint.Max != nil || constraint.Step != nil {
		allowed := map[string]any{}
		if constraint.Min != nil {
			allowed["min"] = *constraint.Min
		}
		if constraint.Max != nil {
			allowed["max"] = *constraint.Max
		}
		if constraint.Step != nil {
			allowed["step"] = *constraint.Step
		}
		return allowed
	}
	return nil
}
