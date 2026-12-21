package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	"encoding/json"
	"fmt"
	"mfncanvas/internal/shared/protocol"
	"strconv"
	"strings"
)

func ResolveImageParameterValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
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

func NormalizeLogicalDefaults(spec CapabilitySpec, defaults map[string]any) (map[string]any, error) {
	if spec.Capability == "image" && spec.ImageParameters != nil {
		parameters := append([]protocol.ImageParameter(nil), spec.ImageParameters...)
		for index := range parameters {
			parameters[index].Required = false
		}
		if _, err := ResolveImageParameterValues(parameters, defaults); err != nil {
			return nil, err
		}
	}
	result := make(map[string]any, len(defaults))
	for rawName, value := range defaults {
		name := CanonicalModelOptionName(spec.Capability, rawName)
		if _, exists := result[name]; exists {
			return nil, settingssvc.BadRequest("默认参数存在重复别名：" + name)
		}
		constraint, ok := spec.Options[name]
		if !ok || !MatchOptionConstraint(name, constraint, value) {
			return nil, settingssvc.BadRequest("默认参数 " + name + " 不在前台模型能力范围内")
		}
		if NormalizedScalar(value) == "*" {
			for _, candidate := range constraint.Values {
				if NormalizedScalar(candidate) != "*" {
					value = candidate
					break
				}
			}
		}
		result[name] = value
	}
	return result, nil
}

// hoistConfigImageParameters 从任务 config.imageParameters 还原到 Input 顶层（硬切后不再挂在 Config 上）。
func HoistConfigImageParameters(input *Input, root map[string]any) {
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

func ImageProtocolParameterEnabled(field ImageProtocolParameter) bool {
	return field.Enabled == nil || *field.Enabled
}

func ImageProtocolParameterAccepts(field ImageProtocolParameter, value any) bool {
	wire := protocol.ImageParameter{
		Name: field.Name, Type: field.Type, Values: field.Values,
		Min: field.Min, Max: field.Max, Step: field.Step, MaxLength: field.MaxLength,
	}
	if wire.Type == "" {
		wire.Type = "string"
	}
	return wire.Accepts(value)
}
