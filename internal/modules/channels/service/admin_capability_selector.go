package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	"fmt"
	"mfncanvas/internal/shared/protocol"
	"strconv"
	"strings"
)

func PriceSelectorTypedValue(kind, text string, raw any) any {
	switch kind {
	case "boolean":
		if text == "true" {
			return true
		}
		if text == "false" {
			return false
		}
	case "number", "integer":
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return number
		}
	}
	if raw != nil {
		return raw
	}
	return text
}

func ContainsString(values []string, want string) bool {
	for _, item := range values {
		if item == want {
			return true
		}
	}
	return false
}

func GenerationImageParametersToProtocol(items []ImageProtocolParameter) []protocol.ImageParameter {
	if items == nil {
		return nil
	}
	out := make([]protocol.ImageParameter, 0, len(items))
	for _, item := range items {
		out = append(out, protocol.ImageParameter{
			Name: item.Name, Label: item.Label, Type: item.Type, Description: item.Description,
			Values: item.Values, Min: item.Min, Max: item.Max, Step: item.Step, MaxLength: item.MaxLength,
			Default: item.Default, Required: item.Required, Pricing: item.Pricing, Binding: item.Binding,
			Encoding: item.Encoding, Models: item.Models, Enabled: item.Enabled,
		})
	}
	return out
}

func ProtocolImageParametersToGeneration(items []protocol.ImageParameter) []ImageProtocolParameter {
	if items == nil {
		return nil
	}
	out := make([]ImageProtocolParameter, 0, len(items))
	for _, item := range items {
		out = append(out, ImageProtocolParameter{
			Name: item.Name, Label: item.Label, Type: item.Type, Description: item.Description,
			Values: item.Values, Min: item.Min, Max: item.Max, Step: item.Step, MaxLength: item.MaxLength,
			Default: item.Default, Required: item.Required, Pricing: item.Pricing, Binding: item.Binding,
			Encoding: item.Encoding, Models: item.Models, Enabled: item.Enabled,
		})
	}
	return out
}

// isVideoPriceSelectorKey 判断视频价格档条件键是否受支持。
func IsVideoPriceSelectorKey(key string) bool {
	switch key {
	case "vquality", "size", "operation", "videoGenerateAudio", "videoSeconds", "imageCount", "fpsBand":
		return true
	default:
		return false
	}
}

// isImageLeafPriceSelectorKey 判断图片价格档条件键是否受支持。
func IsImageLeafPriceSelectorKey(key string) bool {
	switch key {
	case "size", "quality", "imageResolution", "operation":
		return true
	default:
		return false
	}
}

func selectorStringMapFromAny(selector map[string]any) map[string]string {
	out := make(map[string]string, len(selector))
	for key, value := range selector {
		key = strings.TrimSpace(key)
		valueText := strings.TrimSpace(fmt.Sprint(value))
		if key == "" || valueText == "" {
			continue
		}
		out[key] = valueText
	}
	return out
}

func ValidatePriceTierSelectorOverlap(selectors []map[string]any) error {
	specific := func(selector map[string]any) map[string]string {
		out := map[string]string{}
		for key, value := range selector {
			text := strings.TrimSpace(fmt.Sprint(value))
			if text == "" || text == "*" || text == "<nil>" {
				continue
			}
			out[key] = text
		}
		return out
	}
	normalized := make([]map[string]string, len(selectors))
	for index, selector := range selectors {
		normalized[index] = specific(selector)
	}
	for index, current := range normalized {
		for previous := 0; previous < index; previous++ {
			other := normalized[previous]
			if len(other) != len(current) {
				continue
			}
			overlap := true
			for key, value := range current {
				existing, ok := other[key]
				if ok && existing != value {
					overlap = false
					break
				}
			}
			if overlap {
				return settingssvc.BadRequest(fmt.Sprintf("价格档 %d 与 %d 条件重复或同优先级重叠，请调整", previous+1, index+1))
			}
		}
	}
	return nil
}
