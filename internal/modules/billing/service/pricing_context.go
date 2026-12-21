package service

import (
	"encoding/json"
	"strconv"
	"strings"
)

func stringifyBillingValue(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		raw, _ := json.Marshal(typed)
		return strings.TrimRight(strings.TrimRight(string(raw), "0"), ".")
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		raw, _ := json.Marshal(value)
		return string(raw)
	}
}

func parsePositiveBillingInt64(value any) int64 {
	if value == nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(stringifyBillingValue(value)), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func billingQuantityFromMaps(input map[string]any, quoteContext map[string]string, key string) int64 {
	if input != nil {
		if v, ok := input[key]; ok {
			if q := parsePositiveBillingInt64(v); q > 0 {
				return q
			}
		}
	}
	if quoteContext != nil {
		if v := strings.TrimSpace(quoteContext[key]); v != "" {
			if q := parsePositiveBillingInt64(v); q > 0 {
				return q
			}
		}
	}
	return 0
}

// RequestedBillingQuantity 预授权用量：与影策一致，视频缺秒数返回 0。
func RequestedBillingQuantity(capability string, input map[string]any, quoteContext map[string]string) int64 {
	capability = strings.ToLower(strings.TrimSpace(capability))
	switch capability {
	case "audio":
		if q := billingQuantityFromMaps(input, quoteContext, "audioSeconds"); q > 0 {
			return q
		}
		return 1
	case "video":
		if q := billingQuantityFromMaps(input, quoteContext, "videoSeconds"); q > 0 {
			return q
		}
		return 0
	default:
		if q := billingQuantityFromMaps(input, quoteContext, "count"); q > 0 {
			return q
		}
		return 1
	}
}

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
			return strings.TrimSpace(stringifyBillingValue(value))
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
		put("vquality", NormalizeBillingResolution(vquality))
	}
	if nested, ok := input["imageParameters"].(map[string]any); ok {
		if resolutionValue, exists := nested["imageResolution"]; exists {
			if text := strings.TrimSpace(stringifyBillingValue(resolutionValue)); text != "" {
				put("imageResolution", text)
			}
		}
		if sizeValue, exists := nested["size"]; exists {
			if text := strings.TrimSpace(stringifyBillingValue(sizeValue)); text != "" {
				put("size", text)
			}
		}
		if qualityValue, exists := nested["quality"]; exists {
			if text := strings.TrimSpace(stringifyBillingValue(qualityValue)); text != "" {
				put("quality", text)
			}
		}
		for key, value := range nested {
			text := strings.TrimSpace(stringifyBillingValue(value))
			if text == "" || key == "size" || key == "quality" || key == "imageResolution" {
				continue
			}
			put(key, text)
		}
	}
	return out
}

// DeriveBillingUsage 从已准入计费输入推导报价/预占共用用量；视频缺秒数时 Quantity=0。
func DeriveBillingUsage(capability string, billInput map[string]any, imageInputs, refCount, refSeconds int64, priceTierID string) BillingUsage {
	quoteContext := BuildBillingQuoteContext(billInput)
	qty := RequestedBillingQuantity(capability, billInput, quoteContext)
	usage := BillingUsage{
		Quantity: qty, Context: quoteContext, PriceTierID: strings.TrimSpace(priceTierID),
		ReferenceVideoCount: refCount, ReferenceVideoSeconds: refSeconds,
	}
	if strings.EqualFold(strings.TrimSpace(capability), "image") {
		usage.ImageOutputs = qty
		usage.ImageInputs = imageInputs
	}
	return usage
}
