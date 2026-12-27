package service

import (
	"fmt"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

const (
	ThinkingLevelOff     = "off"
	ThinkingLevelMinimal = "minimal"
	ThinkingLevelLow     = "low"
	ThinkingLevelMedium  = "medium"
	ThinkingLevelHigh    = "high"
	ThinkingLevelMax     = "max"

	ThinkingIntentAuto = "auto"
	ThinkingIntentDeep = "deep"

	ThinkingModeNone   = "none"
	ThinkingModeToggle = "toggle"
	ThinkingModeLevels = "levels"
	ThinkingModeAlways = "always"

	ThinkingSwitchNone         = "none"
	ThinkingSwitchOmit         = "omit"
	ThinkingSwitchEffortNone   = "effort-none"
	ThinkingSwitchEnableFlag   = "enable-flag"
	ThinkingSwitchThinkingType = "thinking-type"
	ThinkingSwitchBudgetZero   = "budget-zero"

	ThinkingIntensityNone        = "none"
	ThinkingIntensityEffort      = "effort"
	ThinkingIntensityBudget      = "budget"
	ThinkingIntensityGeminiLevel = "gemini-level"
	ThinkingIntensityModelSuffix = "model-suffix"

	thinkingWireGemini          = "gemini"
	thinkingBudgetFloor         = 1024
	thinkingBudgetFallbackLimit = 16384
)

// thinkingBudgetRatio 返回档位对应的预算比例；未配置档位回退到 medium。
func thinkingBudgetRatio(level string) float64 {
	switch level {
	case ThinkingLevelMinimal:
		return 0.1
	case ThinkingLevelLow:
		return 0.2
	case ThinkingLevelMedium:
		return 0.4
	case ThinkingLevelHigh:
		return 0.6
	case ThinkingLevelMax:
		return 0.8
	default:
		return 0.4
	}
}

// thinkingLevelOrder 返回思考档位从低到高的排序。
func thinkingLevelOrder() []string {
	return []string{ThinkingLevelOff, ThinkingLevelMinimal, ThinkingLevelLow, ThinkingLevelMedium, ThinkingLevelHigh, ThinkingLevelMax}
}

// thinkingEffortFieldsForWire 返回接口格式允许写入 effort 的字段位置。
func thinkingEffortFieldsForWire(wire string) []string {
	switch wire {
	case protocol.TextWireChatCompletion:
		return []string{"reasoning_effort", "reasoning.effort"}
	case protocol.TextWireResponses:
		return []string{"reasoning.effort"}
	case protocol.TextWireClaude:
		return []string{"output_config.effort"}
	default:
		return nil
	}
}

// thinkingBudgetFieldsForWire 返回接口格式允许写入思考预算的字段位置。
func thinkingBudgetFieldsForWire(wire string) []string {
	switch wire {
	case protocol.TextWireChatCompletion:
		return []string{"thinking_budget", "reasoning.max_tokens"}
	case protocol.TextWireClaude:
		return []string{"thinking.budget_tokens"}
	case thinkingWireGemini:
		return []string{"generationConfig.thinkingConfig.thinkingBudget"}
	default:
		return nil
	}
}

// thinkingSwitchWiresForKind 返回思考开关写法支持的接口格式。
func thinkingSwitchWiresForKind(kind string) []string {
	switch kind {
	case ThinkingSwitchEffortNone:
		return []string{protocol.TextWireChatCompletion, protocol.TextWireResponses}
	case ThinkingSwitchEnableFlag:
		return []string{protocol.TextWireChatCompletion}
	case ThinkingSwitchThinkingType:
		return []string{protocol.TextWireChatCompletion, protocol.TextWireClaude}
	case ThinkingSwitchBudgetZero:
		return []string{protocol.TextWireChatCompletion, thinkingWireGemini}
	default:
		return nil
	}
}

// textThinkingPreset 每次返回全新预设副本，避免调用方修改嵌套 Levels/Values 污染其他请求。
func textThinkingPreset(name string) (TextThinkingConfig, bool) {
	switch name {
	case "openai-gpt5":
		return TextThinkingConfig{Mode: ThinkingModeLevels, Levels: []string{"off", "minimal", "low", "medium", "high", "max"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEffortNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Values: map[string]string{"max": "xhigh"}}}, true
	case "openai-o":
		return TextThinkingConfig{Mode: ThinkingModeAlways, Levels: []string{"low", "medium", "high"}, Default: "medium",
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort}}, true
	case "claude-adaptive":
		return TextThinkingConfig{Mode: ThinkingModeAlways, Levels: []string{"low", "medium", "high", "max"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Field: "output_config.effort"}}, true
	case "claude-budget":
		return TextThinkingConfig{Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"}, Default: "off",
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchOmit}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityBudget, Field: "thinking.budget_tokens"}}, true
	case "gemini-3-pro":
		return TextThinkingConfig{Mode: ThinkingModeAlways, Levels: []string{"low", "high"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityGeminiLevel}}, true
	case "gemini-3-flash":
		return TextThinkingConfig{Mode: ThinkingModeAlways, Levels: []string{"minimal", "low", "medium", "high"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityGeminiLevel}}, true
	case "gemini-2.5":
		return TextThinkingConfig{Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchBudgetZero}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityBudget}}, true
	case "deepseek":
		return TextThinkingConfig{Mode: ThinkingModeLevels, Levels: []string{"off", "low", "high", "max"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchThinkingType}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Field: "reasoning_effort"}}, true
	case "qwen-hybrid":
		return TextThinkingConfig{Mode: ThinkingModeToggle, Levels: []string{"off", "medium"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEnableFlag}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityNone}}, true
	case "qwen-budget":
		return TextThinkingConfig{Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEnableFlag}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityBudget, Field: "thinking_budget"}}, true
	case "thinking-type-toggle":
		return TextThinkingConfig{Mode: ThinkingModeToggle, Levels: []string{"off", "medium"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchThinkingType}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityNone}}, true
	case "openrouter":
		return TextThinkingConfig{Mode: ThinkingModeLevels, Levels: []string{"off", "minimal", "low", "medium", "high", "max"},
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEffortNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Field: "reasoning.effort"}}, true
	case "model-suffix":
		return TextThinkingConfig{Mode: ThinkingModeToggle, Levels: []string{"off", "medium"}, Default: "off",
			Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchOmit}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityModelSuffix, Values: map[string]string{"medium": "-thinking"}}}, true
	default:
		return TextThinkingConfig{}, false
	}
}

// NormalizeTextThinkingConfig 展开预设并校验。wire 为空时只做通用校验。
func NormalizeTextThinkingConfig(value *TextThinkingConfig, wire string, maxOutputTokens int) (*TextThinkingConfig, error) {
	if value == nil {
		return nil, nil
	}
	config := *value
	config.Preset = strings.TrimSpace(config.Preset)
	if preset, ok := textThinkingPreset(config.Preset); ok {
		if config.Mode == "" {
			config.Mode = preset.Mode
		}
		if config.Levels == nil {
			config.Levels = append([]string(nil), preset.Levels...)
		}
		if config.Default == "" && value.Mode == "" {
			config.Default = preset.Default
		}
		if config.Switch.Kind == "" {
			config.Switch = preset.Switch
		}
		if config.Intensity.Kind == "" {
			config.Intensity = preset.Intensity
			config.Intensity.Values = cloneStringMap(preset.Intensity.Values)
		}
	}
	config.Mode = strings.TrimSpace(config.Mode)
	if config.Mode == ThinkingModeNone {
		return &TextThinkingConfig{Preset: config.Preset, Mode: ThinkingModeNone, Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityNone}}, nil
	}
	if config.Mode != ThinkingModeToggle && config.Mode != ThinkingModeLevels && config.Mode != ThinkingModeAlways {
		return nil, fmt.Errorf("思考模式仅支持 none、toggle、levels 或 always")
	}
	levels, err := normalizeThinkingLevels(config.Levels)
	if err != nil {
		return nil, err
	}
	config.Levels = levels
	hasOff := thinkingLevelsContain(levels, ThinkingLevelOff)
	switch config.Mode {
	case ThinkingModeToggle:
		if len(levels) != 2 || !hasOff {
			return nil, fmt.Errorf("开关型思考只能配置「关闭」加一个开启档位")
		}
	case ThinkingModeAlways:
		if hasOff {
			return nil, fmt.Errorf("必须思考的模型不能包含「关闭」档位")
		}
	case ThinkingModeLevels:
		if len(levels) < 2 {
			return nil, fmt.Errorf("分档思考至少需要两个档位")
		}
	}
	config.Default = strings.TrimSpace(config.Default)
	if config.Default != "" && !thinkingLevelsContain(levels, config.Default) {
		return nil, fmt.Errorf("默认思考档位必须属于支持的档位")
	}
	config.Switch.Kind = strings.TrimSpace(config.Switch.Kind)
	switch config.Switch.Kind {
	case ThinkingSwitchNone:
		if hasOff {
			return nil, fmt.Errorf("思考开关为「不能关闭」时不能包含「关闭」档位")
		}
	case ThinkingSwitchOmit, ThinkingSwitchEffortNone, ThinkingSwitchEnableFlag, ThinkingSwitchBudgetZero:
	case ThinkingSwitchThinkingType:
		config.Switch.OnValue = strings.TrimSpace(config.Switch.OnValue)
		switch config.Switch.OnValue {
		case "", "enabled", "auto", "adaptive":
		default:
			return nil, fmt.Errorf("thinking.type 开启值仅支持 enabled、auto 或 adaptive")
		}
	default:
		return nil, fmt.Errorf("思考开关方式无效")
	}
	if err := normalizeThinkingIntensity(&config.Intensity, levels, maxOutputTokens); err != nil {
		return nil, err
	}
	if config.Switch.Kind == ThinkingSwitchEffortNone && config.Intensity.Kind != ThinkingIntensityEffort {
		return nil, fmt.Errorf("「effort 发 none 关闭」需要强度方式为 effort")
	}
	if config.Switch.Kind == ThinkingSwitchBudgetZero && config.Intensity.Kind != ThinkingIntensityBudget {
		return nil, fmt.Errorf("「预算发 0 关闭」需要强度方式为 budget")
	}
	if wire != "" {
		if err := validateTextThinkingWire(&config, wire); err != nil {
			return nil, err
		}
	}
	return &config, nil
}

func normalizeThinkingLevels(values []string) ([]string, error) {
	seen := map[string]bool{}
	for _, value := range values {
		level := strings.TrimSpace(value)
		if !isThinkingLevel(level) {
			return nil, fmt.Errorf("思考档位 %q 无效", value)
		}
		seen[level] = true
	}
	levels := make([]string, 0, len(seen))
	for _, level := range thinkingLevelOrder() {
		if seen[level] {
			levels = append(levels, level)
		}
	}
	if len(levels) == 0 {
		return nil, fmt.Errorf("请至少配置一个思考档位")
	}
	return levels, nil
}

func normalizeThinkingIntensity(value *ThinkingIntensityConfig, levels []string, maxOutputTokens int) error {
	value.Kind = strings.TrimSpace(value.Kind)
	value.Field = strings.TrimSpace(value.Field)
	for level := range value.Values {
		if !thinkingLevelsContain(levels, level) || level == ThinkingLevelOff {
			return fmt.Errorf("思考取值映射里的档位 %q 不在支持的开启档位中", level)
		}
	}
	for level := range value.Budgets {
		if !thinkingLevelsContain(levels, level) || level == ThinkingLevelOff {
			return fmt.Errorf("思考预算里的档位 %q 不在支持的开启档位中", level)
		}
	}
	switch value.Kind {
	case ThinkingIntensityNone:
		value.Field, value.Values, value.Budgets = "", nil, nil
	case ThinkingIntensityEffort:
		value.Budgets = nil
		for level, wireValue := range value.Values {
			if strings.TrimSpace(wireValue) == "" {
				return fmt.Errorf("档位 %s 的上游取值不能为空", level)
			}
		}
		if value.Field != "" && !thinkingFieldAllowed(ThinkingIntensityEffort, value.Field) {
			return fmt.Errorf("思考强度字段不在允许的写入位置中")
		}
	case ThinkingIntensityBudget:
		value.Values = nil
		for level, budget := range value.Budgets {
			if budget < thinkingBudgetFloor {
				return fmt.Errorf("档位 %s 的思考预算不能小于 %d", level, thinkingBudgetFloor)
			}
			if maxOutputTokens > 0 && budget >= maxOutputTokens {
				return fmt.Errorf("档位 %s 的思考预算必须小于最大输出 Token", level)
			}
		}
		if value.Field != "" && !thinkingFieldAllowed(ThinkingIntensityBudget, value.Field) {
			return fmt.Errorf("思考预算字段不在允许的写入位置中")
		}
	case ThinkingIntensityGeminiLevel:
		value.Field, value.Budgets = "", nil
	case ThinkingIntensityModelSuffix:
		value.Field, value.Budgets = "", nil
		for _, level := range levels {
			if level == ThinkingLevelOff {
				continue
			}
			suffix := strings.TrimSpace(value.Values[level])
			if suffix == "" || strings.ContainsAny(suffix, " /?#") {
				return fmt.Errorf("档位 %s 需要配置不含空格和斜杠的模型名后缀", level)
			}
		}
	default:
		return fmt.Errorf("思考强度方式无效")
	}
	return nil
}

func validateTextThinkingWire(config *TextThinkingConfig, wire string) error {
	if wires := thinkingSwitchWiresForKind(config.Switch.Kind); len(wires) > 0 && !containsCapabilityString(wires, wire) {
		return fmt.Errorf("当前接口格式（%s）不支持这种思考开关写法", wire)
	}
	switch config.Intensity.Kind {
	case ThinkingIntensityEffort:
		if _, ok := thinkingEffortField(config.Intensity.Field, wire); !ok {
			return fmt.Errorf("当前接口格式（%s）不支持 effort 思考强度或该字段", wire)
		}
	case ThinkingIntensityBudget:
		if _, ok := thinkingBudgetField(config.Intensity.Field, wire); !ok {
			return fmt.Errorf("当前接口格式（%s）不支持思考预算或该字段", wire)
		}
	case ThinkingIntensityGeminiLevel:
		if wire != thinkingWireGemini {
			return fmt.Errorf("thinkingLevel 只适用于 Gemini generateContent 接口")
		}
	case ThinkingIntensityModelSuffix:
		if wire == thinkingWireGemini {
			return fmt.Errorf("Gemini generateContent 的模型名在请求路径里，不能用模型名后缀切换思考")
		}
	}
	if wire == thinkingWireGemini && config.Intensity.Kind == ThinkingIntensityNone && config.Mode != ThinkingModeAlways {
		return fmt.Errorf("Gemini generateContent 需要配置 thinkingLevel 或 thinkingBudget")
	}
	return nil
}

func thinkingFieldAllowed(kind, field string) bool {
	wires := []string{protocol.TextWireChatCompletion, protocol.TextWireResponses, protocol.TextWireClaude, thinkingWireGemini}
	for _, wire := range wires {
		var items []string
		if kind == ThinkingIntensityEffort {
			items = thinkingEffortFieldsForWire(wire)
		} else {
			items = thinkingBudgetFieldsForWire(wire)
		}
		if containsCapabilityString(items, field) {
			return true
		}
	}
	return false
}

func thinkingEffortField(field, wire string) (string, bool) {
	return thinkingDeclaredField(thinkingEffortFieldsForWire(wire), field)
}

func thinkingBudgetField(field, wire string) (string, bool) {
	return thinkingDeclaredField(thinkingBudgetFieldsForWire(wire), field)
}

func thinkingDeclaredField(allowed []string, field string) (string, bool) {
	if len(allowed) == 0 {
		return "", false
	}
	if field == "" {
		return allowed[0], true
	}
	if containsCapabilityString(allowed, field) {
		return field, true
	}
	return "", false
}

func thinkingLevelRank(level string) int {
	for index, item := range thinkingLevelOrder() {
		if item == level {
			return index
		}
	}
	return -1
}

func isThinkingLevel(level string) bool { return thinkingLevelRank(level) >= 0 }

func thinkingLevelsContain(levels []string, want string) bool {
	return containsCapabilityString(levels, want)
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

// ValidateThinkingLevelRequest 校验请求侧思考档位：空、auto、deep 或统一档位。
func ValidateThinkingLevelRequest(value string) error {
	switch strings.TrimSpace(value) {
	case "", ThinkingIntentAuto, ThinkingIntentDeep:
		return nil
	}
	if isThinkingLevel(strings.TrimSpace(value)) {
		return nil
	}
	return fmt.Errorf("思考等级 %q 无效，仅支持 off、minimal、low、medium、high、max、auto、deep", value)
}

// ApplyTextThinking 按已保存的思考合同把档位写进上游请求体。未声明思考时不写入。
// 返回是否开启了思考。
