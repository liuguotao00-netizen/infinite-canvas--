package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
)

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

func normalizeCatalogOptions(options []channelModelCatalogOptionRaw) []ChannelModelCatalogOption {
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

// FetchChannelModelCatalog 拉取上游模型目录（管理端渠道与用户 POST /ai/models 共用）。
func FetchChannelModelCatalog(request ChannelModelsRequest) ([]ChannelModelCatalogItem, error) {
	baseURL := strings.TrimSpace(request.BaseURL)
	apiKey := strings.TrimSpace(request.APIKey)
	if baseURL == "" {
		return nil, BadAuthRequest("请填写 Base URL")
	}
	if apiKey == "" {
		return nil, BadAuthRequest("请填写 API Key")
	}
	channel := request.toModelChannel()
	channel.APIKey = apiKey
	return fetchAdminChannelModelCatalog(channel, request.Headers)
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

func finalizeChannelModelCatalog(channel model.ModelChannel, headers []outbound.OutboundHeader, catalog []ChannelModelCatalogItem) []ChannelModelCatalogItem {
	catalog = uniqueSortedCatalogItems(catalog)
	return extendChannelModelCatalog(
		strings.TrimSpace(channel.BaseURL),
		strings.TrimSpace(channel.APIFormat),
		headers,
		catalog,
	)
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

func catalogItemFromUpstream(id, displayName, modelType string, endpoints []string) ChannelModelCatalogItem {
	name := strings.TrimPrefix(strings.TrimSpace(id), "models/")
	return ChannelModelCatalogItem{
		ID:                     name,
		DisplayName:            strings.TrimSpace(displayName),
		ModelType:              normalizeCatalogModelType(modelType),
		SupportedEndpointTypes: normalizeCatalogEndpointTypes(endpoints),
	}
}

func uniqueSortedCatalogItems(items []ChannelModelCatalogItem) []ChannelModelCatalogItem {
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

func fetchAdminChannelModelCatalog(channel model.ModelChannel, extraHeaders []outbound.OutboundHeader) ([]ChannelModelCatalogItem, error) {
	var (
		catalog []ChannelModelCatalogItem
		err     error
	)
	switch normalizeChannelAPIFormat(channel.APIFormat) {
	case ChannelAPIFormatGemini:
		catalog, err = fetchGeminiAdminChannelModelCatalog(channel)
	default:
		catalog, err = fetchOpenAICompatibleAdminChannelModelCatalog(channel)
	}
	if err != nil {
		return nil, err
	}
	return finalizeChannelModelCatalog(channel, extraHeaders, catalog), nil
}

func fetchOpenAICompatibleAdminChannelModelCatalog(channel model.ModelChannel) ([]ChannelModelCatalogItem, error) {
	request, err := http.NewRequest(http.MethodGet, buildOpenAIModelChannelURL(channel, "/models"), nil)
	if err != nil {
		return nil, err
	}
	applyChannelCatalogAuth(request, channel)
	response, err := adminModelHTTPClient.Do(request)
	if err != nil {
		return nil, safeMessageError{message: "读取模型失败：上游接口无响应或网络不可达"}
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode >= http.StatusBadRequest {
		return nil, readAdminChannelError(body, response.StatusCode, "读取模型失败")
	}
	var payload struct {
		Data []struct {
			ID                     string `json:"id"`
			Name                   string `json:"name"`
			DisplayName            string `json:"display_name"`
			ModelType              string `json:"model_type"`
			SupportedEndpointTypes []string `json:"supported_endpoint_types"`
			DefaultParameters      struct {
				AspectRatio     string `json:"aspect_ratio"`
				DurationSeconds string `json:"duration_seconds"`
				Resolution      string `json:"resolution"`
			} `json:"default_parameters"`
			Options struct {
				AspectRatio     []channelModelCatalogOptionRaw `json:"aspect_ratio"`
				DurationSeconds []channelModelCatalogOptionRaw `json:"duration_seconds"`
				Resolution      []channelModelCatalogOptionRaw `json:"resolution"`
			} `json:"options"`
			SupportsImages *bool `json:"supports_images"`
			MinImages      *int  `json:"min_images"`
			MaxImages      *int  `json:"max_images"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil, safeMessageError{message: "读取模型失败：上游响应无法解析"}
	}
	result := make([]ChannelModelCatalogItem, 0, len(payload.Data))
	for _, item := range payload.Data {
		id := strings.TrimSpace(firstNonEmpty(item.ID, item.Name))
		if id == "" {
			continue
		}
		entry := catalogItemFromUpstream(id, item.DisplayName, item.ModelType, item.SupportedEndpointTypes)
		entry.DefaultParameters = ChannelModelCatalogDefaultParameters{
			AspectRatio:     strings.TrimSpace(item.DefaultParameters.AspectRatio),
			DurationSeconds: strings.TrimSpace(item.DefaultParameters.DurationSeconds),
			Resolution:      strings.TrimSpace(item.DefaultParameters.Resolution),
		}
		entry.Options = ChannelModelCatalogOptions{
			AspectRatio:     normalizeCatalogOptions(item.Options.AspectRatio),
			DurationSeconds: normalizeCatalogOptions(item.Options.DurationSeconds),
			Resolution:      normalizeCatalogOptions(item.Options.Resolution),
		}
		entry.SupportsImages = item.SupportsImages
		entry.MinImages = item.MinImages
		entry.MaxImages = item.MaxImages
		result = append(result, entry)
	}
	result = uniqueSortedCatalogItems(result)
	if len(result) == 0 {
		return nil, safeMessageError{message: "上游模型列表为空"}
	}
	return result, nil
}

func fetchGeminiAdminChannelModelCatalog(channel model.ModelChannel) ([]ChannelModelCatalogItem, error) {
	result := []ChannelModelCatalogItem{}
	pageToken := ""
	for {
		path := "/v1beta/models"
		if pageToken != "" {
			path += "?pageToken=" + url.QueryEscape(pageToken)
		}
		request, err := http.NewRequest(http.MethodGet, BuildGeminiChannelURL(channel, path), nil)
		if err != nil {
			return nil, err
		}
		applyChannelCatalogAuth(request, channel)
		response, err := adminModelHTTPClient.Do(request)
		if err != nil {
			return nil, safeMessageError{message: "读取模型失败：上游接口无响应或网络不可达"}
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode >= http.StatusBadRequest {
			return nil, readAdminChannelError(body, response.StatusCode, "读取模型失败")
		}
		var payload struct {
			Models []struct {
				Name                       string   `json:"name"`
				DisplayName                string   `json:"display_name"`
				ModelType                  string   `json:"model_type"`
				SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
				SupportedEndpointTypes     []string `json:"supported_endpoint_types"`
			} `json:"models"`
			NextPageToken string `json:"nextPageToken"`
		}
		if json.Unmarshal(body, &payload) != nil {
			return nil, safeMessageError{message: "读取模型失败：上游响应无法解析"}
		}
		for _, item := range payload.Models {
			name := strings.TrimPrefix(strings.TrimSpace(item.Name), "models/")
			if name == "" {
				continue
			}
			if strings.Contains(strings.ToLower(name), "embed") {
				continue
			}
			methods := strings.Join(item.SupportedGenerationMethods, ",")
			if !strings.Contains(methods, "generateContent") && !strings.Contains(methods, "predictLongRunning") {
				continue
			}
			endpoints := item.SupportedEndpointTypes
			if len(endpoints) == 0 {
				endpoints = item.SupportedGenerationMethods
			}
			result = append(result, catalogItemFromUpstream(name, item.DisplayName, item.ModelType, endpoints))
		}
		pageToken = strings.TrimSpace(payload.NextPageToken)
		if pageToken == "" {
			break
		}
	}
	result = uniqueSortedCatalogItems(result)
	if len(result) == 0 {
		return nil, safeMessageError{message: "Gemini 模型列表为空"}
	}
	return result, nil
}