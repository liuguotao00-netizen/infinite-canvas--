package service

import (
	"strings"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// NormalizePrivateSetting 归一化私有设置中的通用配置（不处理渠道模型，渠道由 channels 端口负责）。
// normalizePayment 允许注入支付域汇率归一化；为空时仅做基础清洗，仍保持销售开关与币种默认值。
func NormalizePrivateSetting(setting settingsdto.PrivateSetting[settingsdto.ChannelConfig], normalizePayment func(settingsdto.PrivatePaymentSetting) settingsdto.PrivatePaymentSetting) settingsdto.PrivateSetting[settingsdto.ChannelConfig] {
	if setting.Channels == nil {
		setting.Channels = []settingsdto.ChannelConfig{}
	}
	setting.APILog = NormalizeAPILogSetting(setting.APILog)
	setting.Runtime = NormalizeRuntimePolicy(setting.Runtime)
	setting.Auth.Sms = NormalizeSmsAuthSetting(setting.Auth.Sms)
	if normalizePayment != nil {
		setting.Payment = normalizePayment(setting.Payment)
	} else {
		setting.Payment = NormalizePrivatePaymentSetting(setting.Payment, nil)
	}
	return setting
}

// KeepPrivateAPIKeys 保存渠道时对留空的 API Key 沿用旧值；按 ID 或名称+BaseURL 匹配。
func KeepPrivateAPIKeys(channels []settingsdto.ChannelConfig, saved []settingsdto.ChannelConfig) {
	for i := range channels {
		current := &channels[i]
		savedChannel, ok := savedChannelByID(current.ID, saved)
		if !ok {
			savedChannel, ok = findSavedChannel(*current, saved, i)
		}
		if !ok {
			continue
		}
		if strings.TrimSpace(current.APIKey) == "" {
			current.APIKey = savedChannel.APIKey
		}
		if strings.TrimSpace(current.UploadAPIKey) == "" {
			current.UploadAPIKey = savedChannel.UploadAPIKey
		}
	}
}

func savedChannelByID(id string, saved []settingsdto.ChannelConfig) (settingsdto.ChannelConfig, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return settingsdto.ChannelConfig{}, false
	}
	for _, item := range saved {
		if item.ID == id {
			return item, true
		}
	}
	return settingsdto.ChannelConfig{}, false
}

func findSavedChannel(channel settingsdto.ChannelConfig, saved []settingsdto.ChannelConfig, index int) (settingsdto.ChannelConfig, bool) {
	for _, item := range saved {
		if item.Name == channel.Name && item.BaseURL == channel.BaseURL {
			return item, true
		}
	}
	if index >= 0 && index < len(saved) {
		return saved[index], true
	}
	return settingsdto.ChannelConfig{}, false
}

// HidePrivateSecrets 返回用于管理端响应的脱敏副本：清空渠道 API Key 与短信厂商密钥。
func HidePrivateSecrets(settings settingsdto.Settings[settingsdto.ChannelConfig]) settingsdto.Settings[settingsdto.ChannelConfig] {
	for i := range settings.Private.Channels {
		settings.Private.Channels[i].APIKey = ""
		settings.Private.Channels[i].UploadAPIKey = ""
	}
	return HidePrivateSmsSecrets(settings)
}

// KeepPrivateSmsSecrets 保存短信配置时，留空的厂商密钥沿用旧值。
func KeepPrivateSmsSecrets(settings *settingsdto.Settings[settingsdto.ChannelConfig], saved settingsdto.Settings[settingsdto.ChannelConfig]) {
	if strings.TrimSpace(settings.Private.Auth.Sms.Aliyun.AccessKeySecret) == "" {
		settings.Private.Auth.Sms.Aliyun.AccessKeySecret = saved.Private.Auth.Sms.Aliyun.AccessKeySecret
	}
	if strings.TrimSpace(settings.Private.Auth.Sms.Tencent.AccessKeySecret) == "" {
		settings.Private.Auth.Sms.Tencent.AccessKeySecret = saved.Private.Auth.Sms.Tencent.AccessKeySecret
	}
}

// HidePrivateSmsSecrets 清空短信厂商密钥。
func HidePrivateSmsSecrets(settings settingsdto.Settings[settingsdto.ChannelConfig]) settingsdto.Settings[settingsdto.ChannelConfig] {
	settings.Private.Auth.Sms.Aliyun.AccessKeySecret = ""
	settings.Private.Auth.Sms.Tencent.AccessKeySecret = ""
	return settings
}
