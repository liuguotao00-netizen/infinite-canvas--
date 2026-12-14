package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"mfncanvas/internal/model"
)

// ChannelModelCatalogItem 是渠道拉取模型目录后的最小合同（影策同构）。
type ChannelModelCatalogItem struct {
	ID                     string   `json:"id"`
	DisplayName            string   `json:"displayName,omitempty"`
	ModelType              string   `json:"modelType,omitempty"`
	SupportedEndpointTypes []string `json:"supportedEndpointTypes,omitempty"`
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

func fetchAdminChannelModelCatalog(channel model.ModelChannel) ([]ChannelModelCatalogItem, error) {
	switch normalizeChannelAPIFormat(channel.APIFormat) {
	case ChannelAPIFormatGemini:
		return fetchGeminiAdminChannelModelCatalog(channel)
	default:
		return fetchOpenAICompatibleAdminChannelModelCatalog(channel)
	}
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
			ID                     string   `json:"id"`
			Name                   string   `json:"name"`
			DisplayName            string   `json:"display_name"`
			ModelType              string   `json:"model_type"`
			SupportedEndpointTypes []string `json:"supported_endpoint_types"`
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
		result = append(result, catalogItemFromUpstream(id, item.DisplayName, item.ModelType, item.SupportedEndpointTypes))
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