package service

import (
	"fmt"
	"strings"
)

// AgentTextModelInfo 是面向 Agent 的文本模型解析与能力投影，不暴露任何渠道凭据。
type AgentTextModelInfo struct {
	RouteID                 string
	LogicalModelID          string
	ChannelID               string
	ModelKey                string
	DisplayName             string
	Provider                string
	Config                  map[string]any
	ContextWindow           int
	MaxTokens               int
	SafeContextWindow       int
	SafeMaxTokens           int
	ContextWindowConfigured bool
	BudgetSource            string
	ThinkingLevels          []string
	ThinkingDefault         string
	SupportsThinking        bool
	SupportsImages          bool
	MaxImages               int
	SupportsNativeTools     bool
}

// AgentMediaModelSelection 是媒体模型的强类型定位（逻辑模型或渠道模型二选一）。
type AgentMediaModelSelection struct {
	Kind           string
	LogicalModelID string
	ChannelID      string
	ModelKey       string
}

// ToMap 输出供 Agent 工具契约消费的模型选择字典。
func (s AgentMediaModelSelection) ToMap() map[string]any {
	if s.Kind == "logical" {
		return map[string]any{"kind": "logical", "logicalModelId": s.LogicalModelID}
	}
	return map[string]any{"kind": "channel", "channelId": s.ChannelID, "modelKey": s.ModelKey}
}

// AgentMediaCandidate 是强类型媒体模型候选，直接携带解码后的 CapabilitySpec/ModelCapabilityConfig，
// 避免预检与时长约束查询走 map[string]any ↔ JSON 原地往返。
type AgentMediaCandidate struct {
	Selection        AgentMediaModelSelection
	Model            string
	ChannelID        string
	Label            string
	Capability       string
	Protocol         string
	Available        bool
	LogicalSpec      *CapabilitySpec
	ChannelConfig    *ModelCapabilityConfig
	ChannelConfigMap map[string]any
	PriceLabel       string
	Defaults         any
	Current          bool
}

// CapabilitySpec 返回该候选模型对应的强类型能力规格（零 JSON 往返）。
func (c AgentMediaCandidate) CapabilitySpec(mode string) (CapabilitySpec, bool) {
	if c.Selection.Kind == "logical" {
		if c.LogicalSpec == nil || c.LogicalSpec.Capability == "" {
			return CapabilitySpec{}, false
		}
		return *c.LogicalSpec, true
	}
	if c.ChannelConfig == nil {
		return CapabilitySpec{}, false
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(c.ChannelConfig, mode)
	return spec, err == nil
}

// ToMap 输出供 Agent 工具契约消费的候选模型摘要。
func (c AgentMediaCandidate) ToMap() map[string]any {
	entry := map[string]any{
		"selection":  c.Selection.ToMap(),
		"model":      c.Model,
		"channelId":  c.ChannelID,
		"label":      c.Label,
		"capability": c.Capability,
		"available":  c.Available,
		"defaults":   c.Defaults,
		"current":    c.Current,
	}
	if c.Selection.Kind == "logical" {
		entry["summary"] = c.LogicalSpec
	} else {
		entry["protocol"] = c.Protocol
		entry["summary"] = map[string]any{
			"capabilityConfig": c.ChannelConfigMap,
			"priceLabel":       c.PriceLabel,
		}
	}
	return entry
}

// ThinkingFromProfile 从文本能力合同提取规范化的思考档位列表、默认档位与支持标志。
func ThinkingFromProfile(profile *ModelCapabilityConfig) ([]string, string, bool) {
	if profile == nil || profile.Text == nil || profile.Text.Thinking == nil || strings.EqualFold(strings.TrimSpace(profile.Text.Thinking.Mode), ThinkingModeNone) {
		return []string{"off"}, "off", false
	}
	thinking := profile.Text.Thinking
	levels, seen := make([]string, 0, len(thinking.Levels)), map[string]bool{}
	for _, level := range thinking.Levels {
		if normalized := strings.ToLower(strings.TrimSpace(level)); normalized != "" && !seen[normalized] {
			seen[normalized] = true
			levels = append(levels, normalized)
		}
	}
	if len(levels) == 0 {
		return []string{"off"}, "off", false
	}
	defaultLevel := strings.ToLower(strings.TrimSpace(thinking.Default))
	if defaultLevel == "" || !seen[defaultLevel] {
		if seen["off"] {
			defaultLevel = "off"
		} else {
			defaultLevel = levels[0]
		}
	}
	return levels, defaultLevel, true
}

// SanitizeResolvedModelConfig 剥离渠道凭据与上游地址，仅保留可安全回传给 Agent 的非敏感模型配置。
func SanitizeResolvedModelConfig(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	out := make(map[string]any, len(config))
	for key, value := range config {
		if key != "apiKey" && key != "secretKey" && key != "baseUrl" && key != "headers" {
			out[key] = value
		}
	}
	return out
}

// PreflightMediaCandidates 基于强类型候选列表与能力匹配规则执行媒体模型预检：
// 校验选模参数合法性、默认选模优先级、可用性、edit_image 必须带真实图片源、CapabilitySpec 约束并归一化参数。
func PreflightMediaCandidates(
	mode string,
	input map[string]any,
	candidates []AgentMediaCandidate,
	matchCapability func(CapabilitySpec, ModelRequestIntent) CapabilityMatch,
) (map[string]any, *AgentMediaCandidate) {
	candidateMaps := make([]map[string]any, 0, len(candidates))
	for _, candidate := range candidates {
		candidateMaps = append(candidateMaps, candidate.ToMap())
	}
	logicalID := strings.TrimSpace(fmt.Sprint(firstNonNilValue(input["logicalModelId"], "")))
	channelID := strings.TrimSpace(fmt.Sprint(firstNonNilValue(input["channelId"], "")))
	modelKey := strings.TrimSpace(fmt.Sprint(firstNonNilValue(input["modelKey"], "")))
	issues := []map[string]any{}
	var selected *AgentMediaCandidate
	if (logicalID != "" && (channelID != "" || modelKey != "")) || ((channelID != "") != (modelKey != "")) {
		issues = append(issues, map[string]any{"code": "invalid_model_selection", "message": "模型选择参数无效：logicalModelId 与 channelId/modelKey 不能同时提供"})
	} else if logicalID != "" || channelID != "" {
		for index := range candidates {
			candidate := &candidates[index]
			if logicalID != "" && candidate.Selection.Kind == "logical" && candidate.Selection.LogicalModelID == logicalID {
				selected = candidate
				break
			}
			if channelID != "" && candidate.Selection.Kind == "channel" && candidate.Selection.ChannelID == channelID && candidate.Selection.ModelKey == modelKey {
				selected = candidate
				break
			}
		}
		if selected == nil {
			code := "model_not_found"
			if channelID != "" {
				code = "channel_model_not_found"
			}
			issues = append(issues, map[string]any{"code": code, "message": "找不到指定的媒体模型，请重新调用 list_models 选择"})
		}
	} else {
		for index := range candidates {
			if candidates[index].Available {
				selected = &candidates[index]
				break
			}
		}
		if selected == nil && len(candidates) > 0 {
			selected = &candidates[0]
		}
		if selected == nil {
			issues = append(issues, map[string]any{"code": "model_not_configured", "message": "尚未配置可用的" + mode + "模型"})
		}
	}
	if selected != nil && !selected.Available {
		issues = append(issues, map[string]any{"code": "model_unavailable", "message": "所选模型当前不可用"})
	}
	if strings.EqualFold(preflightString(input["action"]), "edit") && mode == "image" && !hasPreflightImageSource(preflightStringSlice(input["sourceTypes"])) {
		issues = append(issues, map[string]any{"code": "image_source_required", "message": "edit_image 至少需要一个真实图片节点作为来源"})
	}
	resolvedSize := preflightString(input["size"])
	if selected != nil {
		spec, hasSpec := selected.CapabilitySpec(mode)
		intent := PreflightIntentFromInput(mode, input)
		if mode == "image" {
			usedDefaultSize := false
			if resolvedSize == "" {
				if defSize := candidateDefaultImageSize(selected, spec, hasSpec); defSize != "" {
					resolvedSize = defSize
					usedDefaultSize = true
					if intent.Options == nil {
						intent.Options = map[string]any{}
					}
					intent.Options["size"] = defSize
				}
			}
			if hasSpec {
				intent = NormalizeImageSizeIntent(spec, intent)
				if normalizedSize, ok := intent.Options["size"].(string); ok && strings.TrimSpace(normalizedSize) != "" {
					resolvedSize = strings.TrimSpace(normalizedSize)
				}
				if usedDefaultSize {
					if sizeConstraint, declared := spec.Options["size"]; declared && resolvedSize != "" && !MatchOptionConstraint("size", sizeConstraint, resolvedSize) {
						fallback := firstAllowedOptionString(sizeConstraint)
						resolvedSize = fallback
						if fallback == "" {
							delete(intent.Options, "size")
						} else {
							intent.Options["size"] = fallback
						}
					} else if _, declared := spec.Options["size"]; !declared && resolvedSize != "" {
						resolvedSize = ""
						delete(intent.Options, "size")
					}
				}
			}
		}
		if matchCapability != nil && hasSpec {
			if match := matchCapability(spec, intent); !match.Matched {
				for _, issue := range match.Issues {
					item := map[string]any{"code": "capability_mismatch", "kind": issue.Kind, "field": issue.Name, "message": issue.Reason}
					if issue.Allowed != nil {
						item["allowedValues"] = issue.Allowed
					}
					issues = append(issues, item)
				}
				if len(match.Issues) == 0 && len(match.Reasons) > 0 {
					issues = append(issues, map[string]any{"code": "capability_mismatch", "message": match.Reasons[0]})
				}
			}
		}
	}
	if len(issues) > 0 {
		return map[string]any{
			"ok": false, "code": preflightString(issues[0]["code"]), "message": preflightString(issues[0]["message"]),
			"issues": issues, "candidates": candidateMaps,
		}, nil
	}
	selectionMap := selected.Selection.ToMap()
	normalized := map[string]any{
		"model": selected.Model, "channelId": selected.ChannelID, "selection": selectionMap,
		"size": resolvedSize, "quality": preflightString(input["quality"]),
		"vquality": preflightString(input["vquality"]), "count": 1,
	}
	if count, ok := preflightNumber(input["count"]); ok {
		normalized["count"] = int(count)
	}
	for _, key := range []string{"generateAudio", "watermark", "promptExtend", "outputFormat", "cameraFixed", "returnLastFrame", "imageParameters", "voice", "instructions", "audioFormat", "audioSpeed"} {
		if v, ok := input[key]; ok {
			if key == "imageParameters" {
				if paramMap, isMap := v.(map[string]any); isMap && resolvedSize != "" {
					if _, hasSize := paramMap["size"]; hasSize {
						copied := make(map[string]any, len(paramMap))
						for k, val := range paramMap {
							copied[k] = val
						}
						copied["size"] = resolvedSize
						v = copied
					}
				}
			}
			normalized[key] = v
		}
	}
	if seconds, ok := preflightNumber(input["seconds"]); ok {
		normalized["videoSeconds"] = int(seconds)
	}
	return map[string]any{
		"ok": true, "mode": mode, "model": selected.Model, "channelId": selected.ChannelID, "selection": selectionMap,
		"normalized": normalized, "candidates": candidateMaps,
	}, selected
}

// PreflightIntentFromInput 从媒体预检入参构造标准 ModelRequestIntent。
func PreflightIntentFromInput(mode string, input map[string]any) ModelRequestIntent {
	options, inputs := map[string]any{}, map[string]int{}
	for _, key := range []string{"size", "quality", "imageResolution", "vquality", "watermark"} {
		if value := preflightString(input[key]); value != "" {
			options[key] = value
		}
	}
	if count, ok := preflightNumber(input["count"]); ok && count > 0 {
		options["count"] = int(count)
	}
	if seconds, ok := preflightNumber(input["seconds"]); ok && seconds > 0 {
		options["videoSeconds"] = int(seconds)
	}
	if genAudio, ok := input["generateAudio"].(bool); ok {
		options["videoGenerateAudio"] = genAudio
	}
	if promptExtend, ok := input["promptExtend"].(bool); ok {
		options["videoPromptExtend"] = promptExtend
	}
	if outFmt := preflightString(input["outputFormat"]); outFmt != "" {
		options["videoOutputFormat"] = strings.ToLower(outFmt)
	}
	if cameraFixed, ok := input["cameraFixed"].(bool); ok {
		options["videoCameraFixed"] = cameraFixed
	}
	if returnLastFrame, ok := input["returnLastFrame"].(bool); ok {
		options["videoReturnLastFrame"] = returnLastFrame
	}
	if params, ok := input["imageParameters"].(map[string]any); ok {
		for k, v := range params {
			options[k] = v
		}
	}
	for _, srcType := range preflightStringSlice(input["sourceTypes"]) {
		switch srcType {
		case "image", "panorama":
			inputs["image"]++
		case "video", "audio":
			inputs[srcType]++
		}
	}
	return ModelRequestIntent{Capability: mode, Operation: preflightString(input["operation"]), Inputs: inputs, Options: options}
}

// VideoDurationConstraintForCandidate 直接从强类型候选能力合同/规格推导视频时长约束（零 JSON 往返）。
func VideoDurationConstraintForCandidate(candidate *AgentMediaCandidate) map[string]any {
	if candidate == nil {
		return nil
	}
	if candidate.ChannelConfig != nil {
		if candidate.ChannelConfig.Video == nil || !VideoDurationSupported(candidate.ChannelConfig.Video) {
			return nil
		}
		return VideoDurationMap(candidate.ChannelConfig.Video.Duration)
	}
	if candidate.LogicalSpec == nil {
		return nil
	}
	constraint, ok := candidate.LogicalSpec.Options["videoSeconds"]
	if !ok {
		return nil
	}
	if len(constraint.Values) > 0 {
		enumValues := make([]any, 0, len(constraint.Values))
		for _, value := range constraint.Values {
			if number, ok := preflightNumber(value); ok && number > 0 {
				enumValues = append(enumValues, int(number))
			}
		}
		if len(enumValues) > 0 {
			return map[string]any{"supported": true, "selection": "enum", "values": enumValues}
		}
	}
	var minVal, maxVal float64
	if constraint.Min != nil {
		minVal = *constraint.Min
	}
	if constraint.Max != nil {
		maxVal = *constraint.Max
	}
	if minVal > 0 || maxVal > 0 {
		out := map[string]any{"supported": true, "selection": "range", "min": int(minVal), "max": int(maxVal)}
		if constraint.Step != nil && *constraint.Step > 0 {
			out["step"] = int(*constraint.Step)
		}
		return out
	}
	return nil
}

// VideoDurationMap 将强类型 VideoDurationConfig 转为面向 Agent 的时长约束字典。
func VideoDurationMap(duration VideoDurationConfig) map[string]any {
	out := map[string]any{"supported": true, "selection": duration.Selection}
	if duration.Default > 0 {
		out["default"] = duration.Default
	}
	if duration.Selection == "enum" || len(duration.Values) > 0 {
		values := make([]any, len(duration.Values))
		for i, value := range duration.Values {
			values[i] = value
		}
		out["selection"], out["values"] = "enum", values
		return out
	}
	out["min"], out["max"] = duration.Min, duration.Max
	if duration.Step > 0 {
		out["step"] = duration.Step
	}
	return out
}

func hasPreflightImageSource(sourceTypes []string) bool {
	for _, sourceType := range sourceTypes {
		if sourceType == "image" || sourceType == "panorama" {
			return true
		}
	}
	return false
}

func firstNonNilValue(value, fallback any) any {
	if value == nil {
		return fallback
	}
	return value
}

func preflightString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func preflightStringSlice(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}

func preflightNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}

func candidateDefaultImageSize(candidate *AgentMediaCandidate, spec CapabilitySpec, hasSpec bool) string {
	if candidate == nil {
		return ""
	}
	if defaults, ok := candidate.Defaults.(map[string]any); ok {
		if size := preflightString(defaults["size"]); size != "" {
			return size
		}
	}
	if hasSpec {
		for _, p := range spec.ImageParameters {
			if p.Name == "size" && p.IsEnabled() && p.Default != nil {
				if text := strings.TrimSpace(fmt.Sprint(p.Default)); text != "" && text != "<nil>" {
					return text
				}
			}
		}
	}
	if candidate.ChannelConfig != nil && candidate.ChannelConfig.Image != nil {
		img := candidate.ChannelConfig.Image
		for _, p := range img.Parameters {
			if p.Name == "size" && imageParameterEnabled(p) && p.Default != nil {
				if text := strings.TrimSpace(fmt.Sprint(p.Default)); text != "" && text != "<nil>" {
					return text
				}
			}
		}
		if size := strings.TrimSpace(img.Size.Default); size != "" {
			return size
		}
	}
	return ""
}

func firstAllowedOptionString(constraint OptionConstraint) string {
	for _, value := range constraint.Values {
		if text, ok := value.(string); ok {
			trimmed := strings.TrimSpace(text)
			if trimmed != "" && trimmed != "*" {
				return trimmed
			}
		}
	}
	return ""
}
