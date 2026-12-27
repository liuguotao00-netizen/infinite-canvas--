// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package plugins

import (
	adminapp "mfncanvas/internal/modules/admin/application"
	adminservice "mfncanvas/internal/modules/admin/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/modules/users/service/eagle"
)

type deletedResponse struct {
	Deleted bool `json:"deleted"`
}

type eagleLibraryResponse struct {
	Library *eagle.EagleLibrary `json:"library"`
}

type eagleItemsResponse struct {
	Items []eagle.EagleItem `json:"items"`
}

type eagleItemResponse struct {
	Item *eagle.EagleCreatedItem `json:"item"`
}

type createdResponse struct {
	Created bool `json:"created"`
}

type pluginStatusesResponse struct {
	Statuses map[string]string                       `json:"statuses"`
	States   map[string]adminservice.PluginStateView `json:"states"`
}

type pluginsResponse struct {
	Plugins []adminapp.AdminPluginListItem          `json:"plugins"`
	States  map[string]adminservice.PluginStateView `json:"states"`
}

type pluginProvidersResponse struct {
	Providers []adminapp.PluginProviderCatalogItem `json:"providers"`
}

type pluginResponse struct {
	Plugin adminapp.AdminPluginListItem `json:"plugin"`
}

type adminPluginStateResponse struct {
	State adminservice.AdminPluginStateView `json:"state"`
}

type pluginStateResponse struct {
	State adminservice.PluginStateView `json:"state"`
}

type requestProtocolsResponse struct {
	Protocols []channelssvc.RequestProtocolView `json:"protocols"`
}

type requestProtocolResponse struct {
	Protocol *channelssvc.RequestProtocolView `json:"protocol"`
}
