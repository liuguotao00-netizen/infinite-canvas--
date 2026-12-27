package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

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
	case "", ThinkingIntentAuto:
		if strings.TrimSpace(config.Default) != "" {
			return config.Default, nil
		}
		// ThinkingModeAlways 且未配置显式 Default 时，auto 意图回落到合理开启档位（优先 medium，否则首个开启档）。
		if config.Mode == ThinkingModeAlways {
			if thinkingLevelsContain(config.Levels, ThinkingLevelMedium) {
				return ThinkingLevelMedium, nil
			}
			for _, level := range config.Levels {
				if level != ThinkingLevelOff {
					return level, nil
				}
			}
		}
		return "", nil
	case ThinkingIntentDeep:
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
	ratio := thinkingBudgetRatio(level)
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
