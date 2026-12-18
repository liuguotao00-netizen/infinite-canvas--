package service

import (
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"

	"mfncanvas/internal/outbound"
	"mfncanvas/internal/provider"
	"mfncanvas/internal/provider/bailian"
)

var catalogPluginsInitOnce sync.Once

func initModelCatalogPlugins() {
	catalogPluginsInitOnce.Do(func() {
		provider.Register(bailian.New())
	})
}

func isProviderCatalogPluginsEnabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("ENABLE_PROVIDER_PLUGINS")))
	return value == "true" || value == "1"
}

// extendChannelModelCatalog 在标准 /models 目录上补充厂商条目（插件不发 HTTP）。
func extendChannelModelCatalog(baseURL string, apiFormat string, headers []outbound.OutboundHeader, catalog []ChannelModelCatalogItem) []ChannelModelCatalogItem {
	if !isProviderCatalogPluginsEnabled() {
		return catalog
	}
	initModelCatalogPlugins()
	discovery := provider.MatchProvider(baseURL, outboundHeadersMap(headers))
	if discovery == nil {
		return catalog
	}
	extra := discovery.AdditionalModels(provider.DiscoveryConfig{
		BaseURL:   baseURL,
		APIFormat: apiFormat,
		Headers:   outboundHeadersMap(headers),
		Region:    modelCatalogRegion(baseURL),
	})
	if len(extra) == 0 {
		return catalog
	}
	indexByID := make(map[string]int, len(catalog)+len(extra))
	for index := range catalog {
		indexByID[catalog[index].ID] = index
	}
	for _, model := range extra {
		item := providerCatalogItem(model)
		if item.ID == "" {
			continue
		}
		if index, exists := indexByID[item.ID]; exists {
			catalog[index] = enrichCatalogItem(catalog[index], item)
			continue
		}
		indexByID[item.ID] = len(catalog)
		catalog = append(catalog, item)
	}
	sort.Slice(catalog, func(left int, right int) bool { return catalog[left].ID < catalog[right].ID })
	return catalog
}

func providerCatalogItem(item provider.Model) ChannelModelCatalogItem {
	modelType := ""
	for _, capability := range item.Capability {
		if normalized := normalizeCatalogModelType(capability); normalized != "" {
			modelType = normalized
			break
		}
	}
	return ChannelModelCatalogItem{
		ID:                     strings.TrimPrefix(strings.TrimSpace(item.ID), "models/"),
		DisplayName:            strings.TrimSpace(item.DisplayName),
		ModelType:              modelType,
		SupportedEndpointTypes: normalizeCatalogEndpointTypes(item.SupportedEndpointTypes),
	}
}

func enrichCatalogItem(current ChannelModelCatalogItem, fallback ChannelModelCatalogItem) ChannelModelCatalogItem {
	if current.DisplayName == "" {
		current.DisplayName = fallback.DisplayName
	}
	if current.ModelType == "" {
		current.ModelType = fallback.ModelType
	}
	if len(current.SupportedEndpointTypes) == 0 {
		current.SupportedEndpointTypes = fallback.SupportedEndpointTypes
	}
	return current
}

func outboundHeadersMap(headers []outbound.OutboundHeader) map[string]string {
	result := make(map[string]string, len(headers))
	for _, header := range headers {
		result[header.Name] = header.Value
	}
	return result
}

func modelCatalogRegion(baseURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if strings.Contains(host, "dashscope-us") {
		return "us-east-1"
	}
	if strings.Contains(host, "ap-southeast-1") {
		return "ap-southeast-1"
	}
	return "cn-beijing"
}
