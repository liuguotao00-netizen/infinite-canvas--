package service

import (
	"encoding/json"
	"sort"
	"strings"
)

// PluginCatalogModelType 从插件目录能力列表中选出首个生成能力，供目录装配复用。
func PluginCatalogModelType(capabilities []string) string {
	for _, capability := range capabilities {
		normalized := strings.ToLower(strings.TrimSpace(capability))
		if normalized == "text" || normalized == "image" || normalized == "video" || normalized == "audio" {
			return normalized
		}
	}
	return ""
}

// ChannelModelCatalogItem 是渠道拉取模型目录后的合同（影策同构）。
type ChannelModelCatalogItem struct {
	ID                     string                               `json:"id"`
	DisplayName            string                               `json:"displayName,omitempty"`
	ModelType              string                               `json:"modelType,omitempty"`
	SupportedEndpointTypes []string                             `json:"supportedEndpointTypes,omitempty"`
	DefaultParameters      ChannelModelCatalogDefaultParameters `json:"defaultParameters,omitempty"`
	Options                ChannelModelCatalogOptions           `json:"options,omitempty"`
	SupportsImages         *bool                                `json:"supportsImages,omitempty"`
	MinImages              *int                                 `json:"minImages,omitempty"`
	MaxImages              *int                                 `json:"maxImages,omitempty"`
}

type ChannelModelCatalogDefaultParameters struct {
	AspectRatio     string `json:"aspectRatio,omitempty"`
	DurationSeconds string `json:"durationSeconds,omitempty"`
	Resolution      string `json:"resolution,omitempty"`
}

type ChannelModelCatalogOptions struct {
	AspectRatio     []ChannelModelCatalogOption `json:"aspectRatio,omitempty"`
	DurationSeconds []ChannelModelCatalogOption `json:"durationSeconds,omitempty"`
	Resolution      []ChannelModelCatalogOption `json:"resolution,omitempty"`
}

type ChannelModelCatalogOption struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

func NormalizeCatalogOptions(options []channelModelCatalogOptionRaw) []ChannelModelCatalogOption {
	seen := map[string]bool{}
	out := make([]ChannelModelCatalogOption, 0, len(options))
	for _, option := range options {
		value := strings.TrimSpace(option.Value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, ChannelModelCatalogOption{Value: value, Label: strings.TrimSpace(option.Label)})
	}
	return out
}

type channelModelCatalogOptionRaw struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ChannelModelIDs 从 catalog 提取排序后的模型 ID。
func ChannelModelIDs(catalog []ChannelModelCatalogItem) []string {
	out := make([]string, 0, len(catalog))
	for _, item := range catalog {
		if id := strings.TrimSpace(item.ID); id != "" {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func normalizeCatalogModelType(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "text", "image", "video", "audio":
		return normalized
	default:
		return ""
	}
}

func normalizeCatalogEndpointTypes(values []string) []string {
	seen := make(map[string]bool, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		item := strings.TrimSpace(value)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		normalized = append(normalized, item)
	}
	return normalized
}

func CatalogItemFromUpstream(id, displayName, modelType string, endpoints []string) ChannelModelCatalogItem {
	name := strings.TrimPrefix(strings.TrimSpace(id), "models/")
	return ChannelModelCatalogItem{
		ID:                     name,
		DisplayName:            strings.TrimSpace(displayName),
		ModelType:              normalizeCatalogModelType(modelType),
		SupportedEndpointTypes: normalizeCatalogEndpointTypes(endpoints),
	}
}

func UniqueSortedCatalogItems(items []ChannelModelCatalogItem) []ChannelModelCatalogItem {
	seen := map[string]bool{}
	out := make([]ChannelModelCatalogItem, 0, len(items))
	for _, item := range items {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		item.ID = id
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type ChannelModelsPagePayload struct {
	Complete      *bool                   `json:"complete"`
	HasMoreCamel  bool                    `json:"hasMore"`
	NextPage      json.RawMessage         `json:"next_page"`
	NextCursor    string                  `json:"next_cursor"`
	Pagination    json.RawMessage         `json:"pagination"`
	HasMore       bool                    `json:"has_more"`
	NextPageToken string                  `json:"nextPageToken"`
	Next          string                  `json:"next"`
	Total         *int                    `json:"total"`
	Data          []ChannelModelsPageItem `json:"data"`
	Models        []ChannelModelsPageItem `json:"models"`
	Code          *int                    `json:"code"`
	Msg           string                  `json:"msg"`
}

type ChannelModelsPageItem struct {
	ID                     string                        `json:"id"`
	Name                   string                        `json:"name"`
	DisplayName            string                        `json:"display_name"`
	ModelType              string                        `json:"model_type"`
	SupportedEndpointTypes []string                      `json:"supported_endpoint_types"`
	DefaultParameters      channelModelCatalogParameters `json:"default_parameters"`
	Options                channelModelCatalogOptionsRaw `json:"options"`
	SupportsImages         *bool                         `json:"supports_images"`
	MinImages              *int                          `json:"min_images"`
	MaxImages              *int                          `json:"max_images"`
}

type channelModelCatalogParameters struct {
	AspectRatio     string `json:"aspect_ratio"`
	DurationSeconds string `json:"duration_seconds"`
	Resolution      string `json:"resolution"`
}

type channelModelCatalogOptionsRaw struct {
	AspectRatio     []channelModelCatalogOptionRaw `json:"aspect_ratio"`
	DurationSeconds []channelModelCatalogOptionRaw `json:"duration_seconds"`
	Resolution      []channelModelCatalogOptionRaw `json:"resolution"`
}
