package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"

	"encoding/json"
	pricevalue "mfncanvas/internal/shared/pricing"
	"strings"
	"time"
)

const ModelCatalogSourceSystem = "system"

type ModelCatalogResponse struct {
	Source            string                 `json:"source"`
	Models            []any                  `json:"models"`
	Channels          []PublicChannelCatalog `json:"channels"`
	DisplayGroupOrder []string               `json:"displayGroupOrder,omitempty"`
}

// PublicModelAvailabilityDay 描述单日模型可用率统计，样本不足 10 时 rate 为 nil。
type PublicModelAvailabilityDay struct {
	Day         string   `json:"day"`
	Rate        *float64 `json:"rate"`
	SampleCount int      `json:"sampleCount"`
	DataState   string   `json:"dataState"`
}

// PublicModelAvailability 是前台模型选择器展示的 24h 可用率与近 10 次健康点条信号，
// 不改变模型 binary Available 判定。
type PublicModelAvailability struct {
	Rate24h        *float64                     `json:"rate24h"`
	SampleCount24h int                          `json:"sampleCount24h"`
	Trend7d        []PublicModelAvailabilityDay `json:"trend7d"`
	RecentResults  []bool                       `json:"recentResults"`
	DataState      string                       `json:"dataState"`
	ComputedAt     time.Time                    `json:"computedAt"`
	DataThrough    *time.Time                   `json:"dataThrough,omitempty"`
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
	ParsedCapability      *ModelCapabilityConfig        `json:"-"`
	DefaultOptions        map[string]string             `json:"defaultOptions,omitempty"`
	PriceTiers            []PublicCatalogPriceTier      `json:"priceTiers"`
	PricingMode           string                        `json:"pricingMode"`
	DisplayPrice          *int64                        `json:"displayPrice,omitempty"`
	PriceLabel            string                        `json:"priceLabel"`
	Available             bool                          `json:"available"`
	Availability          *PublicModelAvailability      `json:"availability,omitempty"`
	ReferenceVideoBilling bool                          `json:"referenceVideoBilling"`
}

type PublicCatalogPriceTier struct {
	ID                                         string                      `json:"id"`
	Selector                                   map[string]string           `json:"selector,omitempty"`
	BillingMode                                string                      `json:"billingMode"`
	PriceCurrency                              string                      `json:"priceCurrency"`
	UnitPriceMicrocredits                      int64                       `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                       `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                       `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                       `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                       `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                       `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                       `json:"referenceVideoOutputTokenPriceMicrocredits"`
	TokenPriceRules                            []pricevalue.TokenPriceRule `json:"tokenPriceRules,omitempty"`
	ImagePricing                               *pricevalue.ImagePricing    `json:"imagePricing,omitempty"`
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
					put("videoGenerateAudio", def)
				}
			}
		}
		if watermark, ok := video["watermark"].(map[string]any); ok {
			if supported, _ := watermark["supported"].(bool); supported {
				if def, ok := watermark["default"].(bool); ok {
					put("videoWatermark", def)
				}
			}
		}
		if promptExtend, ok := video["promptExtend"].(map[string]any); ok {
			if supported, _ := promptExtend["supported"].(bool); supported {
				if def, ok := promptExtend["default"].(bool); ok {
					put("videoPromptExtend", def)
				}
			}
		}
		if cameraFixed, ok := video["cameraFixed"].(map[string]any); ok {
			if supported, _ := cameraFixed["supported"].(bool); supported {
				if def, ok := cameraFixed["default"].(bool); ok {
					put("videoCameraFixed", def)
				}
			}
		}
		if returnLastFrame, ok := video["returnLastFrame"].(map[string]any); ok {
			if supported, _ := returnLastFrame["supported"].(bool); supported {
				if def, ok := returnLastFrame["default"].(bool); ok {
					put("videoReturnLastFrame", def)
				}
			}
		}
		if outputFormat, ok := video["outputFormat"].(map[string]any); ok {
			if supported, _ := outputFormat["supported"].(bool); supported {
				put("videoOutputFormat", outputFormat["default"])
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
