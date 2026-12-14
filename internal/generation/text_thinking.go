package generation

import (
	"encoding/json"
	"fmt"
	"strings"

	"mfncanvas/internal/protocol"
)

const (
	ThinkingLevelOff     = "off"
	ThinkingLevelMinimal = "minimal"
	ThinkingLevelLow     = "low"
	ThinkingLevelMedium  = "medium"
	ThinkingLevelHigh    = "high"
	ThinkingLevelMax     = "max"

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

var thinkingBudgetRatios = map[string]float64{
	ThinkingLevelMinimal: 0.1, ThinkingLevelLow: 0.2, ThinkingLevelMedium: 0.4, ThinkingLevelHigh: 0.6, ThinkingLevelMax: 0.8,
}

var thinkingLevelOrder = []string{ThinkingLevelOff, ThinkingLevelMinimal, ThinkingLevelLow, ThinkingLevelMedium, ThinkingLevelHigh, ThinkingLevelMax}

var thinkingEffortFields = map[string][]string{
	protocol.TextWireChatCompletion: {"reasoning_effort", "reasoning.effort"},
	protocol.TextWireResponses:      {"reasoning.effort"},
	protocol.TextWireClaude:         {"output_config.effort"},
}

var thinkingBudgetFields = map[string][]string{
	protocol.TextWireChatCompletion: {"thinking_budget", "reasoning.max_tokens"},
	protocol.TextWireClaude:         {"thinking.budget_tokens"},
	thinkingWireGemini:              {"generationConfig.thinkingConfig.thinkingBudget"},
}

var thinkingSwitchWires = map[string][]string{
	ThinkingSwitchEffortNone:   {protocol.TextWireChatCompletion, protocol.TextWireResponses},
	ThinkingSwitchEnableFlag:   {protocol.TextWireChatCompletion},
	ThinkingSwitchThinkingType: {protocol.TextWireChatCompletion, protocol.TextWireClaude},
	ThinkingSwitchBudgetZero:   {protocol.TextWireChatCompletion, thinkingWireGemini},
}

var textThinkingPresets = map[string]TextThinkingConfig{
	"openai-gpt5": {Mode: ThinkingModeLevels, Levels: []string{"off", "minimal", "low", "medium", "high", "max"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEffortNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Values: map[string]string{"max": "xhigh"}}},
	"openai-o": {Mode: ThinkingModeAlways, Levels: []string{"low", "medium", "high"}, Default: "medium",
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort}},
	"claude-adaptive": {Mode: ThinkingModeAlways, Levels: []string{"low", "medium", "high", "max"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Field: "output_config.effort"}},
	"claude-budget": {Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"}, Default: "off",
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchOmit}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityBudget, Field: "thinking.budget_tokens"}},
	"gemini-3-pro": {Mode: ThinkingModeAlways, Levels: []string{"low", "high"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityGeminiLevel}},
	"gemini-3-flash": {Mode: ThinkingModeAlways, Levels: []string{"minimal", "low", "medium", "high"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityGeminiLevel}},
	"gemini-2.5": {Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchBudgetZero}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityBudget}},
	"deepseek": {Mode: ThinkingModeLevels, Levels: []string{"off", "low", "high", "max"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchThinkingType}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Field: "reasoning_effort"}},
	"qwen-hybrid": {Mode: ThinkingModeToggle, Levels: []string{"off", "medium"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEnableFlag}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityNone}},
	"qwen-budget": {Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEnableFlag}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityBudget, Field: "thinking_budget"}},
	"thinking-type-toggle": {Mode: ThinkingModeToggle, Levels: []string{"off", "medium"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchThinkingType}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityNone}},
	"openrouter": {Mode: ThinkingModeLevels, Levels: []string{"off", "minimal", "low", "medium", "high", "max"},
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchEffortNone}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityEffort, Field: "reasoning.effort"}},
	"model-suffix": {Mode: ThinkingModeToggle, Levels: []string{"off", "medium"}, Default: "off",
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchOmit}, Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityModelSuffix, Values: map[string]string{"medium": "-thinking"}}},
}

// NormalizeTextThinkingConfig 展开预设并校验。wire 为空时只做通用校验。
func NormalizeTextThinkingConfig(value *TextThinkingConfig, wire string, maxOutputTokens int) (*TextThinkingConfig, error) {
	if value == nil {
		return nil, nil
	}
	config := *value
	config.Preset = strings.TrimSpace(config.Preset)
	if preset, ok := textThinkingPresets[config.Preset]; ok {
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
	for _, level := range thinkingLevelOrder {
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
		if value.Field != "" && !thinkingFieldAllowed(thinkingEffortFields, value.Field) {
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
		if value.Field != "" && !thinkingFieldAllowed(thinkingBudgetFields, value.Field) {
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
	if wires, ok := thinkingSwitchWires[config.Switch.Kind]; ok && !containsCapabilityString(wires, wire) {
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

func thinkingFieldAllowed(fields map[string][]string, field string) bool {
	for _, items := range fields {
		if containsCapabilityString(items, field) {
			return true
		}
	}
	return false
}

func thinkingEffortField(field, wire string) (string, bool) {
	return thinkingDeclaredField(thinkingEffortFields, field, wire)
}

func thinkingBudgetField(field, wire string) (string, bool) {
	return thinkingDeclaredField(thinkingBudgetFields, field, wire)
}

func thinkingDeclaredField(fields map[string][]string, field, wire string) (string, bool) {
	allowed := fields[wire]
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
	for index, item := range thinkingLevelOrder {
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
	case "", "auto", "deep":
		return nil
	}
	if isThinkingLevel(strings.TrimSpace(value)) {
		return nil
	}
	return fmt.Errorf("思考等级 %q 无效，仅支持 off、minimal、low、medium、high、max、auto、deep", value)
}

// ApplyTextThinking 按已保存的思考合同把档位写进上游请求体。未声明思考时不写入。
// 返回是否开启了思考。
func ApplyTextThinking(body map[string]any, input Input, wire string) bool {
	if body == nil {
		return false
	}
	if wire == protocol.TextWireClaude {
		delete(body, "temperature")
		delete(body, "top_p")
		delete(body, "top_k")
	}
	config := savedTextThinking(input)
	level, err := resolveThinkingLevel(config, input.TextOptions.ThinkingLevel)
	if err != nil || level == "" || config == nil {
		return false
	}
	return writeTextThinking(body, config, level, wire, input.MaxOutputTokens)
}

func savedTextThinking(input Input) *TextThinkingConfig {
	if input.Config.CapabilityConfig == nil || input.Config.CapabilityConfig.Text == nil {
		return nil
	}
	return input.Config.CapabilityConfig.Text.Thinking
}

func resolveThinkingLevel(config *TextThinkingConfig, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if err := ValidateThinkingLevelRequest(requested); err != nil {
		return "", err
	}
	if config == nil || config.Mode == ThinkingModeNone || len(config.Levels) == 0 {
		return "", nil
	}
	switch requested {
	case "", "auto":
		return config.Default, nil
	case "deep":
		deepest := ""
		for _, level := range config.Levels {
			if level != ThinkingLevelOff && level != ThinkingLevelMax {
				deepest = level
			}
		}
		if deepest == "" {
			deepest = config.Levels[len(config.Levels)-1]
		}
		return deepest, nil
	}
	if thinkingLevelsContain(config.Levels, requested) {
		return requested, nil
	}
	if requested == ThinkingLevelOff {
		return config.Levels[0], nil
	}
	target := thinkingLevelRank(requested)
	best, bestDistance := "", 0
	for _, level := range config.Levels {
		if level == ThinkingLevelOff {
			continue
		}
		distance := thinkingLevelRank(level) - target
		if distance < 0 {
			distance = -distance
		}
		if best == "" || distance < bestDistance {
			best, bestDistance = level, distance
		}
	}
	if best == "" {
		return ThinkingLevelOff, nil
	}
	return best, nil
}

func writeTextThinking(body map[string]any, config *TextThinkingConfig, level, wire string, maxOutputTokens int) bool {
	if level == ThinkingLevelOff {
		switch config.Switch.Kind {
		case ThinkingSwitchEffortNone:
			if field, ok := thinkingEffortField(config.Intensity.Field, wire); ok {
				setThinkingField(body, field, "none")
			}
		case ThinkingSwitchEnableFlag:
			body["enable_thinking"] = false
		case ThinkingSwitchThinkingType:
			body["thinking"] = map[string]any{"type": "disabled"}
		case ThinkingSwitchBudgetZero:
			if field, ok := thinkingBudgetField(config.Intensity.Field, wire); ok {
				setThinkingField(body, field, 0)
			}
		}
		return false
	}
	switch config.Switch.Kind {
	case ThinkingSwitchEnableFlag:
		body["enable_thinking"] = true
	case ThinkingSwitchThinkingType:
		onValue := strings.TrimSpace(config.Switch.OnValue)
		if onValue == "" {
			onValue = "enabled"
		}
		body["thinking"] = map[string]any{"type": onValue}
	}
	switch config.Intensity.Kind {
	case ThinkingIntensityEffort:
		field, ok := thinkingEffortField(config.Intensity.Field, wire)
		if !ok {
			return false
		}
		value := config.Intensity.Values[level]
		if strings.TrimSpace(value) == "" {
			value = level
		}
		setThinkingField(body, field, value)
		if wire == protocol.TextWireClaude {
			body["thinking"] = map[string]any{"type": "adaptive"}
		}
	case ThinkingIntensityBudget:
		field, ok := thinkingBudgetField(config.Intensity.Field, wire)
		if !ok {
			return false
		}
		budget := thinkingBudgetFor(config, level, thinkingOutputLimit(body, wire, maxOutputTokens))
		if wire == protocol.TextWireClaude {
			body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
			ensureClaudeThinkingMaxTokens(body, budget, maxOutputTokens)
		} else {
			setThinkingField(body, field, budget)
		}
	case ThinkingIntensityGeminiLevel:
		value := config.Intensity.Values[level]
		if strings.TrimSpace(value) == "" {
			value = level
		}
		setThinkingField(body, "generationConfig.thinkingConfig.thinkingLevel", value)
	case ThinkingIntensityModelSuffix:
		if modelName, ok := body["model"].(string); ok && modelName != "" {
			suffix := config.Intensity.Values[level]
			if suffix != "" && !strings.HasSuffix(modelName, suffix) {
				body["model"] = modelName + suffix
			}
		}
	}
	if wire == protocol.TextWireResponses {
		if reasoning, ok := body["reasoning"].(map[string]any); ok {
			reasoning["summary"] = "auto"
		} else {
			body["reasoning"] = map[string]any{"summary": "auto"}
		}
	}
	return true
}

func thinkingOutputLimit(body map[string]any, wire string, maxOutputTokens int) int {
	for _, field := range []string{"max_tokens", "max_output_tokens", "max_completion_tokens"} {
		if value := intFromAny(body[field]); value > 0 {
			return value
		}
	}
	if wire == thinkingWireGemini {
		if config, ok := body["generationConfig"].(map[string]any); ok {
			if value := intFromAny(config["maxOutputTokens"]); value > 0 {
				return value
			}
		}
	}
	if maxOutputTokens > 0 {
		return maxOutputTokens
	}
	return thinkingBudgetFallbackLimit
}

func thinkingBudgetFor(config *TextThinkingConfig, level string, limit int) int {
	if config != nil && config.Intensity.Budgets != nil {
		if budget := config.Intensity.Budgets[level]; budget > 0 {
			return budget
		}
	}
	ratio := thinkingBudgetRatios[level]
	if ratio == 0 {
		ratio = thinkingBudgetRatios[ThinkingLevelMedium]
	}
	budget := int(float64(limit) * ratio)
	if budget < thinkingBudgetFloor {
		budget = thinkingBudgetFloor
	}
	return budget
}

func ensureClaudeThinkingMaxTokens(body map[string]any, budget, maxOutputTokens int) {
	current := intFromAny(body["max_tokens"])
	required := budget + thinkingBudgetFloor
	if current > budget {
		return
	}
	if maxOutputTokens > 0 && required > maxOutputTokens {
		required = maxOutputTokens
	}
	if required <= budget {
		required = budget + 1
	}
	body["max_tokens"] = required
}

func setThinkingField(body map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	if len(parts) == 0 || path == "" {
		return
	}
	current := body
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

func intFromAny(value any) int {
	switch number := value.(type) {
	case int:
		return number
	case int64:
		return int(number)
	case float64:
		return int(number)
	case json.Number:
		parsed, err := number.Int64()
		if err != nil {
			return 0
		}
		return int(parsed)
	}
	return 0
}
