package service

import (
	"strings"
)

// BuildBillingQuoteContext 统一创建任务与前端报价的计费上下文键（硬切，无静默别名残留）。
// 输入可含客户端别名；输出只保留规范键：
// size / quality / imageResolution / resolution / ratio / operation /
// seconds / videoSeconds / audioSeconds / videoGenerateAudio / vquality。
func BuildBillingQuoteContext(capability string, input map[string]any) map[string]string {
	out := map[string]string{}
	if input == nil {
		return out
	}
	capability = strings.ToLower(strings.TrimSpace(capability))
	put := func(key, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		out[key] = value
	}
	read := func(keys ...string) string {
		for _, key := range keys {
			if value, ok := input[key]; ok {
				text := strings.TrimSpace(stringifyCatalogValue(value))
				if text != "" {
					return text
				}
			}
		}
		return ""
	}

	put("size", read("size"))
	put("quality", read("quality"))
	put("imageResolution", read("imageResolution"))
	put("seconds", read("seconds"))
	put("videoSeconds", read("videoSeconds", "seconds"))
	put("audioSeconds", read("audioSeconds"))
	put("videoGenerateAudio", read("videoGenerateAudio"))
	// 硬切：只认合同键 operation，禁止 mode/videoMode 静默别名。
	put("operation", read("operation"))

	resolution := read("resolution", "vquality")
	put("resolution", normalizeBillingResolution(resolution))
	if vquality := read("vquality", "resolution"); vquality != "" {
		put("vquality", vquality)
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

	if capability == "video" {
		if ratio := read("ratio", "size"); ratio != "" {
			put("ratio", ratio)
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

// billingResolutionLabel 价档 resolution 字段：视频只用 resolution，图片用 imageResolution/size。
func billingResolutionLabel(capability string, quoteContext map[string]string) string {
	if quoteContext == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(capability)) {
	case "video":
		return strings.TrimSpace(quoteContext["resolution"])
	case "image":
		return adminFirstNonEmpty(quoteContext["imageResolution"], quoteContext["size"])
	default:
		return adminFirstNonEmpty(quoteContext["resolution"], quoteContext["size"])
	}
}
