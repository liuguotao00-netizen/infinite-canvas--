package application

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
)

const catalogResponseMaxBytes = 8 << 20

// ChannelAPIFormatForCatalog 拉目录只接受 openai / gemini；空值视为 openai。
func ChannelAPIFormatForCatalog(value string) (string, error) {
	raw := strings.ToLower(strings.TrimSpace(value))
	if raw == "" {
		return channelssvc.ChannelAPIFormatOpenAI, nil
	}
	if raw == channelssvc.ChannelAPIFormatOpenAI || raw == channelssvc.ChannelAPIFormatGemini {
		return raw, nil
	}
	return "", kernel.BadRequest("接口协议不支持拉取模型")
}

// FetchChannelModelCatalog 拉取上游模型目录（管理端渠道与用户 POST /ai/models 共用）。
func (svc Service) FetchChannelModelCatalog(request channelssvc.ChannelModelsRequest) ([]channelssvc.ChannelModelCatalogItem, error) {
	baseURL := strings.TrimSpace(request.BaseURL)
	apiKey := strings.TrimSpace(request.APIKey)
	if baseURL == "" {
		return nil, kernel.BadRequest("请填写 Base URL")
	}
	if apiKey == "" {
		return nil, kernel.BadRequest("请填写 API Key")
	}
	channel := request.ToModelChannel()
	channel.APIKey = apiKey
	return svc.fetchAdminChannelModelCatalog(svc.requestContext(), channel, request.Headers)
}

func (svc Service) finalizeChannelModelCatalog(channel channelsdto.ModelChannel, headers []outbound.OutboundHeader, catalog []channelssvc.ChannelModelCatalogItem) []channelssvc.ChannelModelCatalogItem {
	catalog = channelssvc.UniqueSortedCatalogItems(catalog)
	return svc.extendChannelModelCatalog(
		strings.TrimSpace(channel.BaseURL),
		strings.TrimSpace(channel.APIFormat),
		headers,
		catalog,
	)
}

func catalogIncompleteError(detail string) error {
	return kernel.NewBusinessError(kernel.ReasonBadGateway, detail)
}

func (svc Service) fetchAdminChannelModelCatalog(ctx context.Context, channel channelsdto.ModelChannel, extraHeaders []outbound.OutboundHeader) ([]channelssvc.ChannelModelCatalogItem, error) {
	apiFormat, err := ChannelAPIFormatForCatalog(channel.APIFormat)
	if err != nil {
		return nil, err
	}
	channel.APIFormat = apiFormat
	catalog, err := svc.fetchPaginatedAdminChannelModelCatalog(ctx, channel, extraHeaders)
	if err != nil {
		return nil, err
	}
	return svc.finalizeChannelModelCatalog(channel, extraHeaders, catalog), nil
}

func catalogListTargetURL(channel channelsdto.ModelChannel, apiFormat string) string {
	if apiFormat == channelssvc.ChannelAPIFormatGemini {
		return channelssvc.BuildGeminiChannelURL(channel, "/v1beta/models")
	}
	return channelssvc.BuildOpenAIModelChannelURL(channel, "/models")
}

func (svc Service) fetchPaginatedAdminChannelModelCatalog(ctx context.Context, channel channelsdto.ModelChannel, extraHeaders []outbound.OutboundHeader) ([]channelssvc.ChannelModelCatalogItem, error) {
	apiFormat, err := ChannelAPIFormatForCatalog(channel.APIFormat)
	if err != nil {
		return nil, err
	}
	parentCtx := kernel.EnsureContext(ctx)
	pageTimeout := 30 * time.Second
	if channel.Timeout > 0 {
		pageTimeout = time.Duration(channel.Timeout) * time.Second
	}
	target := catalogListTargetURL(channel, apiFormat)
	allItems := []channelssvc.ChannelModelsPageItem{}
	pageURL := target
	seenPages := map[string]bool{}
	for page := 0; ; page++ {
		if page >= 20 || seenPages[pageURL] {
			return nil, catalogIncompleteError("模型目录分页未完整结束，本次未更新读取结果")
		}
		seenPages[pageURL] = true
		pageCtx, cancelPage := context.WithTimeout(parentCtx, pageTimeout)
		httpReq, err := http.NewRequestWithContext(pageCtx, http.MethodGet, pageURL, nil)
		if err != nil {
			cancelPage()
			return nil, err
		}
		channelssvc.ApplyChannelCatalogAuth(httpReq, channel)
		outbound.ApplyOutboundHeaders(httpReq, extraHeaders)
		pool := svc.deps.Pool
		if pool == nil {
			cancelPage()
			return nil, kernel.NewBusinessError(kernel.ReasonBadGateway, "读取模型失败：出站客户端尚未初始化")
		}
		response, err := pool.OutboundHTTPClient(pageTimeout).Do(httpReq)
		if err != nil {
			cancelPage()
			return nil, kernel.NewBusinessError(kernel.ReasonBadGateway, "读取模型失败：上游接口无响应或网络不可达")
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, catalogResponseMaxBytes+1))
		response.Body.Close()
		cancelPage()
		if readErr != nil {
			return nil, kernel.NewBusinessError(kernel.ReasonBadGateway, "读取模型失败：上游响应读取中断或超时")
		}
		if len(body) > catalogResponseMaxBytes {
			return nil, catalogIncompleteError("模型目录响应超过大小限制，本次未更新读取结果")
		}
		if response.StatusCode >= http.StatusBadRequest {
			return nil, channelssvc.ReadAdminChannelError(body, response.StatusCode, "读取模型失败")
		}
		var payload channelssvc.ChannelModelsPagePayload
		if json.Unmarshal(body, &payload) != nil {
			return nil, kernel.NewBusinessError(kernel.ReasonBadGateway, "读取模型失败：上游响应无法解析")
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
		if apiFormat == channelssvc.ChannelAPIFormatGemini {
			pageItems = payload.Models
		}
		if pageItems == nil {
			return nil, catalogIncompleteError("模型服务未返回完整目录数组，本次未更新读取结果")
		}
		for _, item := range pageItems {
			if strings.TrimSpace(kernel.FirstNonBlankRaw(item.ID, item.Name)) == "" {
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
		if apiFormat == channelssvc.ChannelAPIFormatGemini && payload.NextPageToken != "" {
			query.Set("pageToken", payload.NextPageToken)
		} else if apiFormat == channelssvc.ChannelAPIFormatOpenAI && payload.HasMore && len(pageItems) > 0 {
			query.Set("after", kernel.FirstNonBlankRaw(pageItems[len(pageItems)-1].ID, pageItems[len(pageItems)-1].Name))
		} else {
			return nil, catalogIncompleteError("模型目录使用不支持的分页格式，本次未更新读取结果")
		}
		next.RawQuery = query.Encode()
		pageURL = next.String()
	}
	result := make([]channelssvc.ChannelModelCatalogItem, 0, len(allItems))
	seen := map[string]bool{}
	for _, item := range allItems {
		id := strings.TrimPrefix(strings.TrimSpace(kernel.FirstNonBlankRaw(item.ID, item.Name)), "models/")
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		entry := channelssvc.CatalogItemFromUpstream(id, item.DisplayName, item.ModelType, item.SupportedEndpointTypes)
		entry.DefaultParameters = channelssvc.ChannelModelCatalogDefaultParameters{
			AspectRatio:     strings.TrimSpace(item.DefaultParameters.AspectRatio),
			DurationSeconds: strings.TrimSpace(item.DefaultParameters.DurationSeconds),
			Resolution:      strings.TrimSpace(item.DefaultParameters.Resolution),
		}
		entry.Options = channelssvc.ChannelModelCatalogOptions{
			AspectRatio:     channelssvc.NormalizeCatalogOptions(item.Options.AspectRatio),
			DurationSeconds: channelssvc.NormalizeCatalogOptions(item.Options.DurationSeconds),
			Resolution:      channelssvc.NormalizeCatalogOptions(item.Options.Resolution),
		}
		entry.SupportsImages = item.SupportsImages
		entry.MinImages = item.MinImages
		entry.MaxImages = item.MaxImages
		result = append(result, entry)
	}
	return channelssvc.UniqueSortedCatalogItems(result), nil
}

// extendChannelModelCatalog 在标准 /models 目录上补充厂商条目。
func (svc Service) extendChannelModelCatalog(baseURL string, apiFormat string, headers []outbound.OutboundHeader, catalog []channelssvc.ChannelModelCatalogItem) []channelssvc.ChannelModelCatalogItem {
	if !channelssvc.IsProviderCatalogPluginsEnabled() || svc.deps.ProviderDiscovery == nil {
		return catalog
	}
	extra := svc.deps.ProviderDiscovery(baseURL, apiFormat, channelssvc.OutboundHeadersMap(headers))
	if len(extra) == 0 {
		return catalog
	}
	indexByID := make(map[string]int, len(catalog)+len(extra))
	for index := range catalog {
		indexByID[catalog[index].ID] = index
	}
	for _, model := range extra {
		id := strings.TrimPrefix(strings.TrimSpace(model.ID), "models/")
		if id == "" {
			continue
		}
		item := channelssvc.CatalogItemFromUpstream(id, model.DisplayName, model.ModelType, model.SupportedEndpointTypes)
		if index, exists := indexByID[id]; exists {
			catalog[index] = channelssvc.EnrichCatalogItem(catalog[index], item)
			continue
		}
		indexByID[id] = len(catalog)
		catalog = append(catalog, item)
	}
	sortCatalogByID(catalog)
	return catalog
}

func sortCatalogByID(catalog []channelssvc.ChannelModelCatalogItem) {
	for i := 1; i < len(catalog); i++ {
		for j := i; j > 0 && catalog[j-1].ID > catalog[j].ID; j-- {
			catalog[j-1], catalog[j] = catalog[j], catalog[j-1]
		}
	}
}
