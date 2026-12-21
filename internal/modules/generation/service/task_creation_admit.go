package service

import (
	"strings"
)

// canvasTextInputWantsStream 默认开流式；仅 textOptions.stream===false 时同步返回全文。
func CanvasTextInputWantsStream(input map[string]any) bool {
	if input == nil {
		return true
	}
	options, _ := input["textOptions"].(map[string]any)
	if options == nil {
		return true
	}
	raw, ok := options["stream"]
	if !ok || raw == nil {
		return true
	}
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		text := strings.ToLower(strings.TrimSpace(typed))
		return text != "false" && text != "0"
	default:
		return true
	}
}

// ensureTaskInputConfig 保证 input.config 存在，供选模三分叉读取。
func EnsureTaskInputConfig(input *map[string]any) {
	if input == nil {
		return
	}
	if *input == nil {
		*input = map[string]any{}
	}
	if _, ok := (*input)["config"].(map[string]any); ok {
		return
	}
	(*input)["config"] = map[string]any{}
}

// TaskResultReferencesOnly 等辅助保持任务创建输入准入规则集中在 service 层。

// generationInputForBilling 计费用量只读 config 中的创作参数（与影策准入后写回一致）。
func GenerationInputForBilling(input map[string]any) map[string]any {
	out := map[string]any{}
	config, _ := input["config"].(map[string]any)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "model", "interfaceType", "apiKey", "secretKey", "baseUrl", "headers", "apiFormat", "providerModelKey", "capabilityConfig", "priceTierId", "protocolRelease", "priceRevision", "profileRevision":
			continue
		default:
			out[key] = value
		}
	}
	return out
}
