package service

import (
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type ChannelProtocolSuggestion struct {
	Protocol   string     `json:"protocol,omitempty"`
	Source     string     `json:"source"`
	Reason     string     `json:"reason,omitempty"`
	Candidates []string   `json:"candidates"`
	SelectedAt *time.Time `json:"selectedAt,omitempty"`
}

func AdminChannelProtocolSuggestion(actor model.AuthUser, channelID, providerModelKey, capability string) (*ChannelProtocolSuggestion, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	channel, err := loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	_ = channel
	key := strings.TrimPrefix(strings.TrimSpace(providerModelKey), "models/")
	capability = normalizeCapability(capability)
	result := &ChannelProtocolSuggestion{Source: "none", Candidates: []string{}}
	if key == "" || capability == "" {
		return result, nil
	}
	selection, err := repository.LatestChannelProtocolSelection(channelID, key, capability)
	if err != nil {
		return nil, err
	}
	if selection != nil {
		result.Protocol = selection.Protocol
		result.Source = "selection"
		at := selection.SelectedAt
		result.SelectedAt = &at
	} else {
		candidates, histErr := repository.ChannelProtocolHistory(channelID, key, capability)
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
	if !bindableProtocolSupportsCapability(result.Protocol, capability) {
		result.Candidates = []string{result.Protocol}
		result.Protocol = ""
		result.Source = "invalid"
		result.Reason = "已记忆的协议当前不可用或不适用于该能力，请重新选择"
	}
	return result, nil
}

func bindableProtocolSupportsCapability(protocolID, capability string) bool {
	protocolID = strings.TrimSpace(protocolID)
	capability = normalizeCapability(capability)
	if protocolID == "" || capability == "" {
		return false
	}
	items, err := ListChannelModelBindableProtocols(capability)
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
