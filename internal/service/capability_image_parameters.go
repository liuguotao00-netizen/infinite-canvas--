package service

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

func resolveImageParameterValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
	allowed := map[string]protocol.ImageParameter{}
	result := imageParameterDefaults(parameters)
	for _, p := range parameters {
		if p.IsEnabled() {
			allowed[p.Name] = p
		}
	}
	for name, value := range values {
		p, ok := allowed[name]
		if !ok {
			return nil, imageParameterAdmissionError(name, "unsupported_value", "当前图片模型未启用参数："+name)
		}
		value = imageParameterValue(p, value)
		if !p.Accepts(value) {
			return nil, imageParameterAdmissionErrorWithAllowed(p.Name, "unsupported_value", imageParameterUnsupportedMessage(p), imageParameterAllowedValues(p))
		}
		value = p.CanonicalValue(value)
		if value != nil && value != "" {
			result[name] = value
		}
	}
	for _, p := range parameters {
		if p.IsEnabled() && p.Required && (result[p.Name] == nil || result[p.Name] == "") {
			return nil, imageParameterAdmissionError(p.Name, "required", "请填写图片参数："+p.Label)
		}
	}
	return result, nil
}

func imageParameterDefaults(parameters []protocol.ImageParameter) map[string]any {
	result := map[string]any{}
	for _, p := range parameters {
		if p.IsEnabled() && p.Default != nil {
			result[p.Name] = p.CanonicalValue(p.Default)
		}
	}
	return result
}

func imageParameterValue(p protocol.ImageParameter, value any) any {
	text, ok := value.(string)
	if !ok || p.Type == "string" {
		return value
	}
	switch p.Type {
	case "boolean":
		if v, err := strconv.ParseBool(text); err == nil {
			return v
		}
	case "number", "integer":
		if v, err := strconv.ParseFloat(text, 64); err == nil {
			return v
		}
	}
	return value
}

func imageParameterUnsupportedMessage(p protocol.ImageParameter) string {
	message := "图片参数超出支持范围：" + p.Label
	if len(p.Values) > 0 {
		limit := len(p.Values)
		if limit > 12 {
			limit = 12
		}
		values := make([]string, 0, limit)
		for _, value := range p.Values[:limit] {
			values = append(values, fmt.Sprint(value))
		}
		message += "；支持值：" + strings.Join(values, "、")
		if len(p.Values) > limit {
			message += "等"
		}
	} else if p.Min != nil || p.Max != nil {
		message += fmt.Sprintf("；范围：%s-%s", formatImageParameterBound(p.Min), formatImageParameterBound(p.Max))
	}
	if p.Default != nil {
		message += "；默认值：" + fmt.Sprint(p.Default)
	}
	if p.Binding == "aspectRatio" && p.Encoding == "pixels" {
		message += "；若使用比例，按 model_list 的 imageSize.presets 选择对应像素尺寸"
	}
	return message
}

func formatImageParameterBound(value *float64) string {
	if value == nil {
		return "不限"
	}
	return strconv.FormatFloat(*value, 'f', -1, 64)
}

func imageParameterAdmissionError(field, issue, message string) error {
	return imageParameterAdmissionErrorWithAllowed(field, issue, message, nil)
}

func imageParameterAdmissionErrorWithAllowed(field, issue, message string, allowedValues any) error {
	details := map[string]any{
		"field":   field,
		"issue":   issue,
		"message": message,
	}
	if allowedValues != nil {
		details["allowedValues"] = allowedValues
	}
	return NewModelError(ErrCodeModelCapabilityNotSupported, message).WithDetails(details)
}

func imageParameterAllowedValues(p protocol.ImageParameter) any {
	if len(p.Values) > 0 {
		return append([]any(nil), p.Values...)
	}
	if p.Min != nil || p.Max != nil {
		allowed := map[string]any{}
		if p.Min != nil {
			allowed["min"] = *p.Min
		}
		if p.Max != nil {
			allowed["max"] = *p.Max
		}
		return allowed
	}
	return nil
}

func normalizeLogicalDefaults(spec CapabilitySpec, defaults map[string]any) (map[string]any, error) {
	if spec.Capability == "image" && spec.ImageParameters != nil {
		parameters := append([]protocol.ImageParameter(nil), spec.ImageParameters...)
		for index := range parameters {
			parameters[index].Required = false
		}
		if _, err := resolveImageParameterValues(parameters, defaults); err != nil {
			return nil, err
		}
	}
	result := make(map[string]any, len(defaults))
	for rawName, value := range defaults {
		name := canonicalModelOptionName(spec.Capability, rawName)
		if _, exists := result[name]; exists {
			return nil, BadAuthRequest("默认参数存在重复别名：" + name)
		}
		constraint, ok := spec.Options[name]
		if !ok || !matchOptionConstraint(name, constraint, value) {
			return nil, BadAuthRequest("默认参数 " + name + " 不在前台模型能力范围内")
		}
		if normalizedScalar(value) == "*" {
			for _, candidate := range constraint.Values {
				if normalizedScalar(candidate) != "*" {
					value = candidate
					break
				}
			}
		}
		result[name] = value
	}
	return result, nil
}

// hoistConfigImageParameters 从任务 config.imageParameters 还原到 Input 顶层（硬切后不再挂在 generation.Config 上）。
func hoistConfigImageParameters(input *generation.Input, root map[string]any) {
	if input == nil || len(input.ImageParameters) > 0 || root == nil {
		return
	}
	config, _ := root["config"].(map[string]any)
	if config == nil {
		return
	}
	if params, ok := config["imageParameters"].(map[string]any); ok && len(params) > 0 {
		input.ImageParameters = params
		return
	}
	if encoded, ok := config["imageParameters"].(string); ok && strings.TrimSpace(encoded) != "" {
		var params map[string]any
		if json.Unmarshal([]byte(encoded), &params) == nil && len(params) > 0 {
			input.ImageParameters = params
		}
	}
}

// applyImageParameterValues 把尺寸、质量、数量和透明背景并入已声明参数并校验。
// 未声明的键（包括 admission 信封）会失败，不会进入出站 ImageParameters。
func applyImageParameterValues(input *generation.Input) error {
	if input == nil || strings.TrimSpace(input.Mode) != "image" {
		return nil
	}
	profile := input.ImageCapability
	if profile == nil && input.Config.CapabilityConfig != nil {
		profile = input.Config.CapabilityConfig.Image
	}
	if profile == nil || profile.Parameters == nil {
		return nil
	}
	parameters := generationImageParametersToProtocol(profile.Parameters)
	values := declaredImageParameterValues(map[string]any{
		"size": input.Config.Size, "imageResolution": input.Config.ImageResolution, "quality": input.Config.Quality,
		"count": input.Config.Count, "transparentBackground": input.Config.TransparentBackground,
		"imageParameters": input.ImageParameters,
	}, parameters)
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	for _, field := range profile.Parameters {
		if field.Name == "size" && imageProtocolParameterAccepts(field, values["size"]) {
			continue
		}
		if field.Name != "size" {
			continue
		}
		sizeText := fmt.Sprint(values["size"])
		if pixels, err := generation.ResolveImageTaskSizeForContract(profile, protocolID, sizeText, input.Config.ImageResolution); err == nil && field.Encoding == "pixels" && imageProtocolParameterAccepts(field, pixels) {
			values["size"] = pixels
		} else if ratio := generation.ImageSizeRatioForContract(profile, sizeText, input.Config.ImageResolution); ratio != "" && imageProtocolParameterAccepts(field, ratio) {
			values["size"] = ratio
		}
	}
	resolved, err := resolveImageParameterValues(parameters, values)
	if err != nil {
		return err
	}
	input.ImageParameters = resolved
	assignResolvedImageField := func(name string, dest *string) {
		value, ok := resolved[name]
		if !ok || value == nil {
			return
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			return
		}
		*dest = text
	}
	assignResolvedImageField("size", &input.Config.Size)
	assignResolvedImageField("imageResolution", &input.Config.ImageResolution)
	assignResolvedImageField("quality", &input.Config.Quality)
	assignResolvedImageField("count", &input.Config.Count)
	assignResolvedImageField("transparentBackground", &input.Config.TransparentBackground)
	if generation.ImageSizePixelOutboundForContract(profile, protocolID) {
		pixels, err := generation.ResolveImageTaskSizeForContract(profile, protocolID, input.Config.Size, input.Config.ImageResolution)
		if err != nil {
			return err
		}
		input.Config.Size = pixels
		if strings.Contains(pixels, ":") {
			return fmt.Errorf("当前比例与分辨率缺少明确的像素尺寸映射")
		}
		for _, field := range profile.Parameters {
			if field.Name == "size" && imageProtocolParameterAccepts(field, input.Config.Size) {
				input.ImageParameters["size"] = input.Config.Size
			}
		}
	} else {
		for _, field := range profile.Parameters {
			if field.Name == "size" && imageProtocolParameterEnabled(field) && field.Encoding == "ratio" && strings.Contains(input.Config.Size, "x") {
				ratio := generation.ImageSizeRatioForContract(profile, input.Config.Size, input.Config.ImageResolution)
				if ratio == "" {
					return fmt.Errorf("当前像素尺寸缺少明确的比例映射")
				}
				input.Config.Size = ratio
			}
		}
	}
	return nil
}

func imageProtocolParameterEnabled(field generation.ImageProtocolParameter) bool {
	return field.Enabled == nil || *field.Enabled
}

func imageProtocolParameterAccepts(field generation.ImageProtocolParameter, value any) bool {
	wire := protocol.ImageParameter{
		Name: field.Name, Type: field.Type, Values: field.Values,
		Min: field.Min, Max: field.Max, Step: field.Step, MaxLength: field.MaxLength,
	}
	if wire.Type == "" {
		wire.Type = "string"
	}
	return wire.Accepts(value)
}
