package application

import (
	"strings"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

// AdminChannelProtocolSuggestion 返回基于显式选择记忆/历史协议的建议协议。
func (svc Service) AdminChannelProtocolSuggestion(actor Actor, channelID, providerModelKey, capability string) (*channelssvc.ChannelProtocolSuggestion, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channel, err := svc.loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	key := strings.TrimPrefix(strings.TrimSpace(providerModelKey), "models/")
	capability = channelssvc.NormalizeCapability(capability)
	result := &channelssvc.ChannelProtocolSuggestion{Source: "none", Candidates: []string{}}
	if key == "" || capability == "" {
		return result, nil
	}
	selection, err := channelsrepository.NewStore(store).LatestChannelProtocolSelection(channel.ID, key, capability)
	if err != nil {
		return nil, err
	}
	if selection != nil {
		result.Protocol = selection.Protocol
		result.Source = "selection"
		at := selection.SelectedAt
		result.SelectedAt = &at
	} else {
		candidates, histErr := channelsrepository.NewStore(store).ChannelProtocolHistory(channel.ID, key, capability)
		if histErr != nil {
			return nil, histErr
		}
		result.Candidates = candidates
		if len(candidates) > 1 {
			result.Source = "conflict"
			result.Reason = "同渠道历史配置存在多个协议，请明确选择"
			return result, nil
		}
		if len(candidates) == 1 {
			result.Protocol = candidates[0]
			result.Source = "history"
		}
	}
	if strings.TrimSpace(result.Protocol) == "" {
		return result, nil
	}
	if !svc.bindableProtocolSupportsCapability(result.Protocol, capability) {
		result.Candidates = []string{result.Protocol}
		result.Protocol = ""
		result.Source = "invalid"
		result.Reason = "已记忆的协议当前不可用或不适用于该能力，请重新选择"
	}
	return result, nil
}

func (svc Service) bindableProtocolSupportsCapability(protocolID, capability string) bool {
	protocolID = strings.TrimSpace(protocolID)
	capability = channelssvc.NormalizeCapability(capability)
	if protocolID == "" || capability == "" {
		return false
	}
	items, err := svc.ListChannelModelBindableProtocols(capability)
	if err != nil {
		return false
	}
	for _, item := range items {
		if strings.TrimSpace(item.ProviderID) == protocolID && item.Enabled {
			return true
		}
	}
	return false
}

// AdminListChannelModelBindableProtocols 管理端协议下拉数据源。
func (svc Service) AdminListChannelModelBindableProtocols(actor Actor, capability string) ([]channelssvc.ChannelModelBindableProtocol, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	return svc.ListChannelModelBindableProtocols(capability)
}

// ListChannelModelBindableProtocols 投影插件协议目录并按能力筛选，再补充工作流协议。
func (svc Service) ListChannelModelBindableProtocols(capability string) ([]channelssvc.ChannelModelBindableProtocol, error) {
	byID := map[string]channelssvc.ChannelModelBindableProtocol{}
	if svc.deps.PluginCenter != nil || svc.deps.PluginProtocolCatalog != nil {
		items, err := svc.pluginProtocolCatalog(capability)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				continue
			}
			caps := append([]string(nil), item.Categories...)
			entry := channelssvc.ChannelModelBindableProtocol{
				ProviderID:        id,
				PluginID:          strings.TrimSpace(item.PluginID),
				Label:             strings.TrimSpace(item.Name),
				Capabilities:      caps,
				Enabled:           item.Enabled && strings.TrimSpace(item.UnavailableReason) == "",
				Version:           strings.TrimSpace(item.Version),
				UnavailableReason: strings.TrimSpace(item.UnavailableReason),
				ImageParameters:   item.ImageParameters,
				VideoModes:        item.VideoModes,
				VideoOutputs:      item.VideoOutputs,
				VideoDrafts:       item.VideoDrafts,
			}
			if release := currentRelease(item.Releases); release != nil {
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
				if len(release.VideoDrafts) > 0 {
					entry.VideoDrafts = release.VideoDrafts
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
	}
	svc.appendWorkflowBindableProtocols(byID, capability)
	out := make([]channelssvc.ChannelModelBindableProtocol, 0, len(byID))
	for _, item := range byID {
		out = append(out, item)
	}
	sortBindableProtocols(out)
	return out, nil
}

func currentRelease(releases []PluginProtocolRelease) *PluginProtocolRelease {
	if len(releases) == 0 {
		return nil
	}
	for index := range releases {
		if releases[index].Current {
			return &releases[index]
		}
	}
	return &releases[0]
}

func sortBindableProtocols(out []channelssvc.ChannelModelBindableProtocol) {
	for i := 1; i < len(out); i++ {
		for j := i; j > 0; j-- {
			left, right := out[j-1], out[j]
			if bindableLess(left, right) {
				break
			}
			out[j-1], out[j] = right, left
		}
	}
}

func bindableLess(left, right channelssvc.ChannelModelBindableProtocol) bool {
	if left.Enabled != right.Enabled {
		return left.Enabled && !right.Enabled
	}
	if left.Label != right.Label {
		return left.Label < right.Label
	}
	return left.ProviderID < right.ProviderID
}

func (svc Service) appendWorkflowBindableProtocols(byID map[string]channelssvc.ChannelModelBindableProtocol, capability string) {
	want := strings.ToLower(strings.TrimSpace(capability))
	rhStatus := ""
	if svc.deps.WorkflowPluginStatuses != nil {
		rhStatus = svc.deps.WorkflowPluginStatuses(svc.store)["runninghub-workflow-provider"]
	}
	rhEnabled := rhStatus == "enabled"
	rhReason := ""
	if !rhEnabled {
		rhReason = "RunningHub 工作流插件未启用"
	}
	specs := []channelssvc.ChannelModelBindableProtocol{
		channelssvc.WorkflowBindableProtocol("runninghub-workflow-image", "RunningHub 图片工作流", "runninghub-workflow-provider", "image", rhEnabled, rhReason),
		channelssvc.WorkflowBindableProtocol("runninghub-workflow-video", "RunningHub 视频工作流", "runninghub-workflow-provider", "video", rhEnabled, rhReason),
		channelssvc.WorkflowBindableProtocol("runninghub-workflow-audio", "RunningHub 音频工作流", "runninghub-workflow-provider", "audio", rhEnabled, rhReason),
		channelssvc.WorkflowBindableProtocol("comfyui-workflow-image", "ComfyUI 图片工作流", "", "image", true, ""),
		channelssvc.WorkflowBindableProtocol("comfyui-workflow-video", "ComfyUI 视频工作流", "", "video", true, ""),
		channelssvc.WorkflowBindableProtocol("comfyui-workflow-audio", "ComfyUI 音频工作流", "", "audio", true, ""),
	}
	for _, item := range specs {
		if want != "" && !channelssvc.ContainsCapability(item.Capabilities, want) {
			continue
		}
		if _, exists := byID[item.ProviderID]; exists {
			continue
		}
		byID[item.ProviderID] = item
	}
}
