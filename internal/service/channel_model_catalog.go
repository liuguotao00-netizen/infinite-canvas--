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

type channelModelsPagePayload struct {
	Complete      *bool                          `json:"complete"`
	HasMoreCamel  bool                           `json:"hasMore"`
	NextPage      json.RawMessage                `json:"next_page"`
	NextCursor    string                         `json:"next_cursor"`
	Pagination    json.RawMessage                `json:"pagination"`
	HasMore       bool                           `json:"has_more"`
	NextPageToken string                         `json:"nextPageToken"`
	Next          string                         `json:"next"`
	Total         *int                           `json:"total"`
	Data          []channelModelsPageItem        `json:"data"`
	Models        []channelModelsPageItem        `json:"models"`
	Code          *int                           `json:"code"`
	Msg           string                         `json:"msg"`
}

type channelModelsPageItem struct {
	ID                     string                         `json:"id"`
	Name                   string                         `json:"name"`
	DisplayName            string                         `json:"display_name"`
	ModelType              string                         `json:"model_type"`
	SupportedEndpointTypes []string                       `json:"supported_endpoint_types"`
	DefaultParameters      channelModelCatalogParameters  `json:"default_parameters"`
	Options                channelModelCatalogOptionsRaw  `json:"options"`
	SupportsImages         *bool                          `json:"supports_images"`
	MinImages              *int                           `json:"min_images"`
	MaxImages              *int                           `json:"max_images"`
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

func catalogIncompleteError(detail string) error {
	return safeMessageError{message: detail}
}

func fetchAdminChannelModelCatalog(channel model.ModelChannel, extraHeaders []outbound.OutboundHeader) ([]ChannelModelCatalogItem, error) {
	apiFormat, err := channelAPIFormatForCatalog(channel.APIFormat)
	if err != nil {
		return nil, err
	}
	channel.APIFormat = apiFormat
	catalog, err := fetchPaginatedAdminChannelModelCatalog(channel, extraHeaders)
	if err != nil {
		return nil, err
	}
	return finalizeChannelModelCatalog(channel, extraHeaders, catalog), nil
}

func catalogListTargetURL(channel model.ModelChannel, apiFormat string) string {
	if apiFormat == ChannelAPIFormatGemini {
		return BuildGeminiChannelURL(channel, "/v1beta/models")
	}
	return buildOpenAIModelChannelURL(channel, "/models")
}

func fetchPaginatedAdminChannelModelCatalog(channel model.ModelChannel, extraHeaders []outbound.OutboundHeader) ([]ChannelModelCatalogItem, error) {
	apiFormat, err := channelAPIFormatForCatalog(channel.APIFormat)
	if err != nil {
		return nil, err
	}
	target := catalogListTargetURL(channel, apiFormat)
	allItems := []channelModelsPageItem{}
	pageURL := target
	seenPages := map[string]bool{}
	for page := 0; ; page++ {
		if page >= 20 || seenPages[pageURL] {
			return nil, catalogIncompleteError("模型目录分页未完整结束，本次未更新读取结果")
		}
		seenPages[pageURL] = true
		request, err := http.NewRequest(http.MethodGet, pageURL, nil)
		if err != nil {
			return nil, err
		}
		applyChannelCatalogAuth(request, channel)
		outbound.ApplyOutboundHeaders(request, extraHeaders)
		response, err := adminModelHTTPClient.Do(request)
		if err != nil {
			return nil, safeMessageError{message: "读取模型失败：上游接口无响应或网络不可达"}
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode >= http.StatusBadRequest {
			return nil, readAdminChannelError(body, response.StatusCode, "读取模型失败")
		}
		var payload channelModelsPagePayload
		if json.Unmarshal(body, &payload) != nil {
			return nil, safeMessageError{message: "读取模型失败：上游响应无法解析"}
		}
		if payload.Code != nil && *payload.Code != 0 {
			return nil, catalogIncompleteError("模型服务返回失败，请检查渠道配置")
		}
		if (payload.Complete != nil && !*payload.Complete) || payload.HasMoreCamel || payload.NextCursor != "" ||
			(len(payload.NextPage) > 0 && string(payload.NextPage) != "null") ||
			(len(payload.Pagination) > 0 && string(payload.Pagination) != "null") {
			return nil, catalogIncompleteError("模型目录未声明完整结束或使用不支持的分页格式，本次未更新读取结果")
		}
		pageItems := payload.Data
		if apiFormat == ChannelAPIFormatGemini {
			pageItems = payload.Models
		}
		if pageItems == nil {
			return nil, catalogIncompleteError("模型服务未返回完整目录数组，本次未更新读取结果")
		}
		for _, item := range pageItems {
			if strings.TrimSpace(firstNonEmpty(item.ID, item.Name)) == "" {
				return nil, catalogIncompleteError("模型目录存在缺少标识的条目，本次未更新读取结果")
			}
		}
		allItems = append(allItems, pageItems...)
		if len(allItems) > 5000 {
			return nil, catalogIncompleteError("模型目录超过 5000 条，本次未更新读取结果")
		}
		if payload.NextPageToken == "" && !payload.HasMore && payload.Next == "" {
			if payload.Total != nil && *payload.Total > len(allItems) {
				return nil, catalogIncompleteError("模型目录条数不完整，本次未更新读取结果")
			}
			break
		}
		next, parseErr := url.Parse(target)
		if parseErr != nil {
			return nil, catalogIncompleteError("模型目录使用不支持的分页格式，本次未更新读取结果")
		}
		query := next.Query()
		if apiFormat == ChannelAPIFormatGemini && payload.NextPageToken != "" {
			query.Set("pageToken", payload.NextPageToken)
		} else if apiFormat == ChannelAPIFormatOpenAI && payload.HasMore && len(pageItems) > 0 {
			query.Set("after", firstNonEmpty(pageItems[len(pageItems)-1].ID, pageItems[len(pageItems)-1].Name))
		} else {
			return nil, catalogIncompleteError("模型目录使用不支持的分页格式，本次未更新读取结果")
		}
		next.RawQuery = query.Encode()
		pageURL = next.String()
	}
	result := make([]ChannelModelCatalogItem, 0, len(allItems))
	seen := map[string]bool{}
	for _, item := range allItems {
		id := strings.TrimPrefix(strings.TrimSpace(firstNonEmpty(item.ID, item.Name)), "models/")
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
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
	return uniqueSortedCatalogItems(result), nil
}