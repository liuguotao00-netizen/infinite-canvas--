package service

import (
	"strings"
)

// BuildBillingQuoteContext 统一创建任务与前端报价的计费上下文键。
// 只认合同键：size / quality / imageResolution / operation /
// videoSeconds / audioSeconds / videoGenerateAudio / vquality。
func BuildBillingQuoteContext(input map[string]any) map[string]string {
	out := map[string]string{}
	if input == nil {
		return out
	}
	put := func(key, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		out[key] = value
	}
	read := func(key string) string {
		if value, ok := input[key]; ok {
			return strings.TrimSpace(stringifyCatalogValue(value))
		}
		return ""
	}

	put("size", read("size"))
	put("quality", read("quality"))
	put("imageResolution", read("imageResolution"))
	put("videoSeconds", read("videoSeconds"))
	put("audioSeconds", read("audioSeconds"))
	put("videoGenerateAudio", read("videoGenerateAudio"))
	put("operation", read("operation"))

	if vquality := read("vquality"); vquality != "" {
		put("vquality", normalizeBillingResolution(vquality))
	}

	if nested, ok := input["imageParameters"].(map[string]any); ok {
		if text := strings.TrimSpace(stringifyCatalogValue(nested["imageResolution"])); text != "" {
			put("imageResolution", text)
		}
		if text := strings.TrimSpace(stringifyCatalogValue(nested["size"])); text != "" {
			put("size", text)
		}
		if text := strings.TrimSpace(stringifyCatalogValue(nested["quality"])); text != "" {
			put("quality", text)
		}
		for key, value := range nested {
			text := strings.TrimSpace(stringifyCatalogValue(value))
			if text == "" || key == "size" || key == "quality" || key == "imageResolution" {
				continue
			}
			put(key, text)
		}
	}

	return out
}

func normalizeBillingResolution(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	trimmed := strings.TrimSuffix(lower, "p")
	if trimmed != lower && trimmed != "" {
		return trimmed + "p"
	}
	return value
}
