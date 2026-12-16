package service

import (
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// LoadSystemChannels 系统渠道真相源（model_channels）。
func LoadSystemChannels() ([]model.ModelChannel, error) {
	channels, err := repository.ListModelChannels()
	if err != nil {
		return nil, err
	}
	out := make([]model.ModelChannel, 0, len(channels))
	for _, channel := range channels {
		item := normalizeModelChannel(channel)
		if transport, err := channelMediaTransport(item.ID); err == nil && transport != nil {
			item.MediaTransport = modelTransportFromGeneration(transport)
		}
		out = append(out, item)
	}
	return out, nil
}

// AttachSystemChannels 把 DB 渠道装配进 settings DTO（不落 settings JSON）。
func AttachSystemChannels(settings model.Settings) (model.Settings, error) {
	channels, err := LoadSystemChannels()
	if err != nil {
		return settings, err
	}
	settings.Private.Channels = channels
	return settings, nil
}

// BootstrapModelChannels 硬切：只同步已有 channel_models / 供应图，不从 settings 导入渠道。
func BootstrapModelChannels() error {
	return EnsureChannelModelsSynced()
}
