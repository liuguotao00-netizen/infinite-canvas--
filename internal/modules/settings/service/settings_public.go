package service

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// NormalizePublicProjection 收口公开设置投影：匿名接口永不下发任何系统渠道信息，channels 固定返回空切片。
func NormalizePublicProjection(setting settingsdto.PublicSetting) settingsdto.PublicSetting {
	setting.ModelChannel.Channels = []settingsdto.PublicModelChannelInfo{}
	return setting
}
