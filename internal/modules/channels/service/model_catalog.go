package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"

	"encoding/json"
	pricevalue "mfncanvas/internal/shared/pricing"

	"strings"
)

const ModelCatalogSourceSystem = "system"

type ModelCatalogResponse struct {
	Source   string                 `json:"source"`
	Models   []any                  `json:"models"`
	Channels []PublicChannelCatalog `json:"channels"`
}

type PublicChannelCatalog struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	DisplayName string               `json:"displayName"`
	SortOrder   int                  `json:"sortOrder"`
	Models      []PublicChannelModel `json:"models"`
}

type PublicChannelModel struct {
	ID                    string                        `json:"id"`
	ModelKey              string                        `json:"modelKey"`
	ChannelLabel          string                        `json:"channelLabel"`
	Tags                  []channelsdto.ChannelModelTag `json:"tags"`
	Description           string                        `json:"description"`
	DisplayName           string                        `json:"displayName"`
	SortOrder             int                           `json:"sortOrder"`
	Icon                  string                        `json:"icon"`
	Capability            string                        `json:"capability"`
	Protocol              string                        `json:"protocol"`
	CapabilityConfig      map[string]any                `json:"capabilityConfig,omitempty"`
	DefaultOptions        map[string]string             `json:"defaultOptions,omitempty"`
	PriceTiers            []PublicCatalogPriceTier      `json:"priceTiers"`
	PricingMode           string                        `json:"pricingMode"`
	DisplayPrice          *int64                        `json:"displayPrice,omitempty"`
	PriceLabel            string                        `json:"priceLabel"`
	Available             bool                          `json:"available"`
	ReferenceVideoBilling bool                          `json:"referenceVideoBilling"`
}

type PublicCatalogPriceTier struct {
	ID                                         string                   `json:"id"`
	Selector                                   map[string]string        `json:"selector,omitempty"`
	BillingMode                                string                   `json:"billingMode"`
	PriceCurrency                              string                   `json:"priceCurrency"`
	UnitPriceMicrocredits                      int64                    `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                    `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                    `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                    `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                    `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                    `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                    `json:"referenceVideoOutputTokenPriceMicrocredits"`
	ImagePricing                               *pricevalue.ImagePricing `json:"imagePricing,omitempty"`
}

type ModelCatalogIntent struct {
	Capability string `json:"capability"`
}

func CatalogDefaultOptions(capability string, capabilityConfig map[string]any) map[string]string {
	if capabilityConfig == nil {
		return nil
	}
	out := map[string]string{}
	put := func(key string, value any) {
		text := strings.TrimSpace(StringifyCatalogValue(value))
		if text != "" {
			out[key] = text
		}
	}
	switch capability {
	case "video":
		video, _ := capabilityConfig["video"].(map[string]any)
		if video == nil {
			return nil
		}
		put("size", video["defaultRatio"])
		put("vquality", video["defaultResolution"])
		put("operation", video["defaultOperation"])
		if duration, ok := video["duration"].(map[string]any); ok {
			put("videoSeconds", duration["default"])
		}
		if audio, ok := video["generateAudio"].(map[string]any); ok {
			if supported, _ := audio["supported"].(bool); supported {
				if def, ok := audio["default"].(bool); ok {
					if def {
						out["videoGenerateAudio"] = "true"
					} else {
						out["videoGenerateAudio"] = "false"
					}
				}
			}
		}
	case "image":
		image, _ := capabilityConfig["image"].(map[string]any)
		if image == nil {
			return nil
		}
		if size, ok := image["size"].(map[string]any); ok {
			put("size", size["default"])
		}
		if quality, ok := image["quality"].(map[string]any); ok {
			put("quality", quality["default"])
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func StringifyCatalogValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strings.TrimRight(strings.TrimRight(jsonNumber(typed), "0"), ".")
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

func jsonNumber(value float64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
