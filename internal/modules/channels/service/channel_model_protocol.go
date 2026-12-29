package service

import (
	"mfncanvas/internal/shared/protocol"
	"strings"
)

// ChannelModelBindableProtocol 是模型绑定唯一合法的协议选项；channel_models.protocol 只存 ProviderID。
type ChannelModelBindableProtocol struct {
	ProviderID        string                                   `json:"providerId"`
	PluginID          string                                   `json:"pluginId"`
	Label             string                                   `json:"label"`
	Capabilities      []string                                 `json:"capabilities"`
	Enabled           bool                                     `json:"enabled"`
	Version           string                                   `json:"version,omitempty"`
	UnavailableReason string                                   `json:"unavailableReason,omitempty"`
	ImageParameters   []protocol.ImageParameter                `json:"imageParameters,omitempty"`
	VideoModes        protocol.VideoModelModes                 `json:"videoModes,omitempty"`
	VideoOutputs      map[string]protocol.VideoOutputLimit     `json:"videoOutputs,omitempty"`
	VideoDrafts       map[string]protocol.VideoDraftCapability `json:"videoDrafts,omitempty"`
}

func WorkflowBindableProtocol(id, label, pluginID, capability string, enabled bool, reason string) ChannelModelBindableProtocol {
	return ChannelModelBindableProtocol{
		ProviderID: id, PluginID: pluginID, Label: label, Capabilities: []string{capability},
		Enabled: enabled, UnavailableReason: reason,
	}
}

func ContainsCapability(values []string, want string) bool {
	for _, item := range values {
		if strings.EqualFold(strings.TrimSpace(item), want) {
			return true
		}
	}
	return false
}
