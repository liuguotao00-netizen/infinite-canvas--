package service

import (
	"fmt"
	"strconv"
	"strings"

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
