package service

import (
	"sort"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/pluginruntime"
	"mfncanvas/internal/protocol"
)

// ChannelModelBindableProtocol 是模型绑定唯一合法的协议选项；channel_models.protocol 只存 ProviderID。
type ChannelModelBindableProtocol struct {
	ProviderID        string                               `json:"providerId"`
	PluginID          string                               `json:"pluginId"`
	Label             string                               `json:"label"`
	Capabilities      []string                             `json:"capabilities"`
	Enabled           bool                                 `json:"enabled"`
	Version           string                               `json:"version,omitempty"`
	UnavailableReason string                               `json:"unavailableReason,omitempty"`
	ImageParameters   []protocol.ImageParameter            `json:"imageParameters,omitempty"`
	VideoModes        protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs      map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
}

// ListChannelModelBindableProtocols 影策同构：从 PluginProviderCatalog 投影，再补工作流协议。
func ListChannelModelBindableProtocols(capability string) ([]ChannelModelBindableProtocol, error) {
	if err := pluginruntime.ResyncBundledPluginsIfStale(); err != nil {
		return nil, err
	}
	catalog := PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), capability, true)
	byID := make(map[string]ChannelModelBindableProtocol, len(catalog))
	for _, item := range catalog {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		caps := make([]string, 0, len(item.Categories))
		for _, c := range item.Categories {
			caps = append(caps, string(c))
		}
		sort.Strings(caps)
		entry := ChannelModelBindableProtocol{
			ProviderID:        id,
			PluginID:          catalogPluginID(item),
			Label:             strings.TrimSpace(item.Name),
			Capabilities:      caps,
			Enabled:           item.Enabled && strings.TrimSpace(item.UnavailableReason) == "",
			Version:           strings.TrimSpace(item.Version),
			UnavailableReason: strings.TrimSpace(item.UnavailableReason),
			ImageParameters:   item.ImageParameters,
			VideoModes:        item.VideoModes,
			VideoOutputs:      item.VideoOutputs,
		}
		if release := catalogCurrentRelease(item); release != nil {
			if entry.PluginID == "" {
				entry.PluginID = strings.TrimSpace(release.PluginID)
			}
			if len(release.ImageParameters) > 0 {
				entry.ImageParameters = release.ImageParameters
			}
			if len(release.VideoModes) > 0 {
				entry.VideoModes = release.VideoModes
			}
			if len(release.VideoOutputs) > 0 {
				entry.VideoOutputs = release.VideoOutputs
			}
			if strings.TrimSpace(release.Version) != "" {
				entry.Version = release.Version
			}
		}
		if entry.Label == "" {
			entry.Label = id
		}
		byID[id] = entry
	}
	appendWorkflowBindableProtocols(byID, capability)
	out := make([]ChannelModelBindableProtocol, 0, len(byID))
	for _, item := range byID {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Enabled != out[j].Enabled {
			return out[i].Enabled && !out[j].Enabled
		}
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].ProviderID < out[j].ProviderID
	})
	return out, nil
}

func catalogCurrentRelease(item PluginProviderCatalogItem) *providerReleaseOption {
	if len(item.Releases) == 0 {
		return nil
	}
	for index := range item.Releases {
		if item.Releases[index].Current {
			return &item.Releases[index]
		}
	}
	return &item.Releases[0]
}

func catalogPluginID(item PluginProviderCatalogItem) string {
	if release := catalogCurrentRelease(item); release != nil {
		if id := strings.TrimSpace(release.PluginID); id != "" {
			return id
		}
	}
	return strings.TrimSpace(item.ID)
}

func appendWorkflowBindableProtocols(byID map[string]ChannelModelBindableProtocol, capability string) {
	want := strings.ToLower(strings.TrimSpace(capability))
	rhEnabled, rhReason := runningHubWorkflowBindableState()
	specs := []ChannelModelBindableProtocol{
		workflowBindableProtocol(string(model.ChannelInterfaceRunningHubImage), "RunningHub 图片工作流", WorkflowPluginRunningHub, "image", rhEnabled, rhReason),
		workflowBindableProtocol(string(model.ChannelInterfaceRunningHubVideo), "RunningHub 视频工作流", WorkflowPluginRunningHub, "video", rhEnabled, rhReason),
		workflowBindableProtocol(string(model.ChannelInterfaceRunningHubAudio), "RunningHub 音频工作流", WorkflowPluginRunningHub, "audio", rhEnabled, rhReason),
		workflowBindableProtocol(string(model.ChannelInterfaceComfyUIImage), "ComfyUI 图片工作流", "", "image", true, ""),
		workflowBindableProtocol(string(model.ChannelInterfaceComfyUIVideo), "ComfyUI 视频工作流", "", "video", true, ""),
		workflowBindableProtocol(string(model.ChannelInterfaceComfyUIAudio), "ComfyUI 音频工作流", "", "audio", true, ""),
	}
	for _, item := range specs {
		if want != "" && !containsCapability(item.Capabilities, want) {
			continue
		}
		if _, exists := byID[item.ProviderID]; exists {
			continue
		}
		byID[item.ProviderID] = item
	}
}

func workflowBindableProtocol(id, label, pluginID, capability string, enabled bool, reason string) ChannelModelBindableProtocol {
	return ChannelModelBindableProtocol{
		ProviderID: id, PluginID: pluginID, Label: label, Capabilities: []string{capability},
		Enabled: enabled, UnavailableReason: reason,
	}
}

func runningHubWorkflowBindableState() (bool, string) {
	if WorkflowPluginStatuses()[WorkflowPluginRunningHub] == "enabled" {
		return true, ""
	}
	return false, "RunningHub 工作流插件未启用"
}

func containsCapability(values []string, want string) bool {
	for _, item := range values {
		if strings.EqualFold(strings.TrimSpace(item), want) {
			return true
		}
	}
	return false
}

func isRegisteredGenerationProvider(providerID string) bool {
	_, ok, err := ResolveGenerationAdapter(providerID)
	return err == nil && ok
}

// ResolveChannelModelProtocol 接受注册表 provider id，以及 RunningHub / ComfyUI 工作流协议。
func ResolveChannelModelProtocol(stored, capability string) (string, error) {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return "", nil
	}
	if IsWorkflowProviderProtocol(stored) {
		want := strings.ToLower(strings.TrimSpace(capability))
		if model.WorkflowProviderProtocolCapability(stored) != want {
			return "", BadAuthRequest("工作流协议与模型能力不匹配")
		}
		return stored, nil
	}
	if !isRegisteredGenerationProvider(stored) {
		return "", BadAuthRequest("请求协议 " + stored + " 未安装或插件未启用")
	}
	if err := ValidateGenerationInterface(capability, stored); err != nil {
		return "", BadAuthRequest(err.Error())
	}
	return stored, nil
}

// CanonicalizeChannelModelProtocolForSave 保存前确认协议已安装且匹配能力。
func CanonicalizeChannelModelProtocolForSave(protocol, capability string) (string, error) {
	protocol = strings.TrimSpace(protocol)
	if protocol == "" {
		return "", BadAuthRequest("请选择调用协议")
	}
	return ResolveChannelModelProtocol(protocol, capability)
}

// AdminListChannelModelBindableProtocols 管理端协议下拉数据源。
func AdminListChannelModelBindableProtocols(actor model.AuthUser, capability string) ([]ChannelModelBindableProtocol, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	return ListChannelModelBindableProtocols(capability)
}
