package service

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// NormalizePublicProjection 把模型渠道库存投影到公开设置中：只输出公开渠道列表与系统提示词。
// 该函数只接受 DTO，不依赖 channels/model。
func NormalizePublicProjection(setting settingsdto.PublicSetting, channels []settingsdto.ChannelConfig) settingsdto.PublicSetting {
	setting.ModelChannel.Channels = PublicChannelInfos(channels)
	return setting
}

// PublicChannelInfos 过滤出公开可用的渠道投影（启用、已配置 BaseURL 且存在模型）。
func PublicChannelInfos(channels []settingsdto.ChannelConfig) []settingsdto.PublicModelChannelInfo {
	result := []settingsdto.PublicModelChannelInfo{}
	for _, channel := range channels {
		if !channel.Enabled || channel.BaseURL == "" || len(channel.Models) == 0 {
			continue
		}
		models := append([]string{}, channel.Models...)
		result = append(result, settingsdto.PublicModelChannelInfo{
			ID:        channel.ID,
			APIFormat: channel.APIFormat,
			Name:      channel.Name,
			BaseURL:   channel.BaseURL,
			Models:    models,
			Timeout:   channel.Timeout,
			Enabled:   channel.Enabled,
			Remark:    channel.Remark,
		})
	}
	return result
}
