package plugins

import (
	adminsvc "mfncanvas/internal/modules/admin/service"
	pluginruntime "mfncanvas/internal/shared/pluginruntime"
	protocol "mfncanvas/internal/shared/protocol"
)

type AdminPluginListItem struct {
	pluginruntime.PluginView
	Management adminsvc.PluginManagementView `json:"management"`
}

type PluginProviderCatalogItem struct {
	ID                string                               `json:"id"`
	Version           string                               `json:"version"`
	Name              string                               `json:"name"`
	Vendor            string                               `json:"vendor"`
	Categories        []protocol.Capability                `json:"categories"`
	Scopes            []protocol.Surface                   `json:"scopes"`
	Create            string                               `json:"create,omitempty"`
	Poll              string                               `json:"poll,omitempty"`
	ContentType       string                               `json:"contentType,omitempty"`
	BaseURL           string                               `json:"baseUrl,omitempty"`
	Enabled           bool                                 `json:"enabled"`
	UnavailableReason string                               `json:"unavailableReason,omitempty"`
	Parameters        []protocol.Parameter                 `json:"parameters,omitempty"`
	ImageParameters   []protocol.ImageParameter            `json:"imageParameters,omitempty"`
	TextWire          string                               `json:"textWire,omitempty"`
	Releases          []ProviderReleaseOption              `json:"releases,omitempty"`
	VideoModes        protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs      map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
}

type ProviderReleaseOption struct {
	protocol.ProviderRelease
	Create          string                               `json:"create"`
	Poll            string                               `json:"poll,omitempty"`
	ImageParameters []protocol.ImageParameter            `json:"imageParameters,omitempty"`
	VideoModes      protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs    map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
}

type AdminPluginListView struct {
	Plugins []AdminPluginListItem                    `json:"plugins"`
	States  map[string]adminsvc.AdminPluginStateView `json:"states"`
}
