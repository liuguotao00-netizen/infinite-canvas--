package application

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

// optionalActor 读取管理员操作者 ID；直接调用用例测试可省略 actor（不写审计）。
func optionalActor(actorIDs []string) string {
	if len(actorIDs) == 0 {
		return ""
	}
	return strings.TrimSpace(actorIDs[0])
}

// PublicSettings 返回站点公开配置；渠道与功能开关分别由渠道模块与 feature_availability 行装配。
func (svc Service) PublicSettings() (settingsdto.PublicSetting, error) {
	settings, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](svc.store)
	if err != nil {
		return settingsdto.PublicSetting{}, err
	}
	settings = svc.normalizeSettings(settings)
	channels, err := svc.loadHydratedChannels(svc.store)
	if err != nil {
		return settingsdto.PublicSetting{}, err
	}
	settings.Public = settingsservice.NormalizePublicProjection(settings.Public, channels)
	features, err := settingsservice.GetFeatureAvailability(svc.store)
	if err != nil {
		return settingsdto.PublicSetting{}, err
	}
	settings.Public.Features = settingsdto.PublicFeatureAvailability{
		CreditsEnabled:              features.CreditsEnabled,
		FrontendModelsEnabled:       features.FrontendModelsEnabled,
		PluginCenterEnabled:         features.PluginCenterEnabled,
		SystemPluginsVisibleToUsers: features.SystemPluginsVisibleToUsers,
	}
	return settings.Public, nil
}

// AdminSettings 返回管理端完整设置视图：装配渠道库存统计并清空所有敏感字段。
func (svc Service) AdminSettings() (AdminSettingsView, error) {
	settings, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](svc.store)
	if err != nil {
		return AdminSettingsView{}, err
	}
	settings = svc.normalizeSettings(settings)
	channels, err := svc.loadChannels(svc.store)
	if err != nil {
		return AdminSettingsView{}, err
	}
	if err := svc.attachInventoryStats(svc.store, channels); err != nil {
		return AdminSettingsView{}, err
	}
	settings.Private.Channels = channels
	return adminSettingsViewFromModel(settingsservice.HidePrivateSecrets(settings)), nil
}

// AdminSiteSettings 读取首页走马灯配置。
func (svc Service) AdminSiteSettings() (settingsdto.PublicSiteSetting, error) {
	settings, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](svc.store)
	if err != nil {
		return settingsdto.PublicSiteSetting{}, err
	}
	return settingsservice.NormalizeSiteSetting(settings.Public.Site), nil
}

// SaveAdminSiteSettings 只更新传入的站点配置项，未传入的部分保持原样。
func (svc Service) SaveAdminSiteSettings(site settingsdto.PublicSiteSetting, actorIDs ...string) (settingsdto.PublicSiteSetting, error) {
	actor := optionalActor(actorIDs)
	saved, err := svc.updateSettingsAudited(actor, "settings.site.update", "保存站点设置", func(_ *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error {
		if site.HomeBanners != nil {
			current.Public.Site.HomeBanners = site.HomeBanners
		}
		return nil
	})
	if err != nil {
		return settingsdto.PublicSiteSetting{}, err
	}
	return saved.Public.Site, nil
}

// SaveAdminPublicSettings 只更新公开配置页负责的字段（提示词等），
// 用户访问开关与站点展示保持原样。模型库存与售价真相在 channel_models。
func (svc Service) SaveAdminPublicSettings(public settingsdto.PublicSetting, actorIDs ...string) (settingsdto.PublicSetting, error) {
	actor := optionalActor(actorIDs)
	saved, err := svc.updateSettingsAudited(actor, "settings.public.update", "保存公开设置", func(tx *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error {
		input := public.ModelChannel
		modelChannel := &current.Public.ModelChannel
		modelChannel.SystemPrompt = input.SystemPrompt
		modelChannel.SystemPrompts = input.SystemPrompts
		channels, err := svc.loadHydratedChannels(tx)
		if err != nil {
			return err
		}
		current.Public = settingsservice.NormalizePublicProjection(current.Public, channels)
		return nil
	})
	if err != nil {
		return settingsdto.PublicSetting{}, err
	}
	return saved.Public, nil
}

// SaveAdminBasicSettings 更新基础设置：访问开关、登录与 AI 日志。
func (svc Service) SaveAdminBasicSettings(input AdminBasicSettingsInput, actorIDs ...string) (AdminSettingsView, error) {
	actor := optionalActor(actorIDs)
	// 先校验原始请求值，禁止用默认化掩盖非法 cron/非正数保留天数。
	if err := settingsservice.ValidateAPILogCleanupSetting(input.Private.APILog.Cleanup); err != nil {
		return AdminSettingsView{}, err
	}
	result, err := svc.updateSettingsAudited(actor, "settings.basic.update", "保存基础设置", func(_ *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error {
		previous := *current
		current.Private.APILog = input.Private.APILog
		current.Public.Auth.AllowRegister = input.Public.Auth.AllowRegister
		current.Public.Auth.Legal = input.Public.Auth.Legal
		settingsservice.KeepPrivateSmsSecrets(current, previous)
		// 再以原始值做严格校验，防止 normalize 后掩盖非法输入。
		return settingsservice.ValidateAPILogCleanupSetting(current.Private.APILog.Cleanup)
	})
	if err != nil {
		return AdminSettingsView{}, err
	}
	svc.refreshLogCleanup()
	return adminSettingsViewFromModel(settingsservice.HidePrivateSecrets(result)), nil
}

// SaveAdminSmsSettings 仅更新短信登录：公开开关与私有厂商/策略配置。
func (svc Service) SaveAdminSmsSettings(enabled bool, sms settingsdto.SmsAuthSetting, actorIDs ...string) (AdminSettingsView, error) {
	actor := optionalActor(actorIDs)
	result, err := svc.updateSettingsAudited(actor, "settings.sms.update", "保存短信登录设置", func(_ *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error {
		previous := *current
		current.Public.Auth.Sms.Enabled = enabled
		current.Private.Auth.Sms = sms
		settingsservice.KeepPrivateSmsSecrets(current, previous)
		return nil
	})
	if err != nil {
		return AdminSettingsView{}, err
	}
	return adminSettingsViewFromModel(settingsservice.HidePrivateSecrets(result)), nil
}

// SaveAdminPaymentSettings 保存销售开关与结算汇率；渠道密钥走支付渠道配置接口。
func (svc Service) SaveAdminPaymentSettings(input AdminPaymentSettingsInput, actorIDs ...string) (AdminSettingsView, error) {
	actor := optionalActor(actorIDs)
	incoming := svc.normalizePayment(input.Private.Payment)
	if incoming.UsdCnyRate != "" {
		if _, err := settingsservice.ParseUSDCnyRateMicros(incoming.UsdCnyRate); err != nil {
			return AdminSettingsView{}, errors.New(err.Error())
		}
	}
	result, err := svc.updateSettingsAudited(actor, "settings.payment.update", "保存支付设置", func(_ *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error {
		current.Private.Payment.Membership = incoming.Membership
		current.Private.Payment.Storage = incoming.Storage
		current.Private.Payment.DefaultCurrency = incoming.DefaultCurrency
		current.Private.Payment.UsdCnyRate = incoming.UsdCnyRate
		return nil
	})
	if err != nil {
		return AdminSettingsView{}, err
	}
	return adminSettingsViewFromModel(settingsservice.HidePrivateSecrets(result)), nil
}

// SaveAdminChannelSettings 只更新模型渠道（写 model_channels），设置行与渠道保存同事务。
func (svc Service) SaveAdminChannelSettings(input AdminChannelSettingsInput, actorIDs ...string) (AdminSettingsView, error) {
	actor := optionalActor(actorIDs)
	if svc.deps.Channels == nil {
		return AdminSettingsView{}, errors.New("渠道配置端口尚未接入")
	}
	var reloaded []settingsdto.ChannelConfig
	saved, err := svc.updateSettingsAudited(actor, "settings.channel.update", "保存渠道设置", func(tx *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error {
		existing, err := svc.loadChannels(tx)
		if err != nil {
			return err
		}
		incoming := svc.deps.Channels.NormalizeChannels(input.Private.Channels)
		settingsservice.KeepPrivateAPIKeys(incoming, existing)
		// 库存真相在 channel_models；保存渠道时忽略表单 models，避免覆盖。
		for i := range incoming {
			incoming[i].Models = nil
		}
		current.Private.Channels = incoming
		if err := svc.deps.Channels.SaveChannels(tx, incoming); err != nil {
			return err
		}
		channels, err := svc.loadChannels(tx)
		if err != nil {
			return err
		}
		if err := svc.deps.Channels.AttachInventoryStats(tx, channels); err != nil {
			return err
		}
		reloaded = channels
		current.Private.Channels = channels
		current.Public = settingsservice.NormalizePublicProjection(current.Public, channels)
		return nil
	})
	if err != nil {
		return AdminSettingsView{}, err
	}
	saved.Private.Channels = reloaded
	saved.Public.ModelChannel.Channels = settingsservice.PublicChannelInfos(reloaded)
	return adminSettingsViewFromModel(settingsservice.HidePrivateSecrets(saved)), nil
}

// RuntimePolicy 返回归一化后的运行时配额策略。
func (svc Service) RuntimePolicy() (settingsdto.RuntimePolicySetting, error) {
	settings, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](svc.store)
	if err != nil {
		return settingsdto.RuntimePolicySetting{}, err
	}
	return settingsservice.NormalizeRuntimePolicy(settings.Private.Runtime), nil
}

// SaveAdminRuntimePolicy 保存运行时配额策略。
func (svc Service) SaveAdminRuntimePolicy(input settingsdto.RuntimePolicySetting, actorIDs ...string) (settingsdto.RuntimePolicySetting, error) {
	actor := optionalActor(actorIDs)
	return svc.saveAdminRuntimePolicyWithAction(input, actor, "settings.runtime_policy.update", "保存运行时策略")
}

// ResetAdminRuntimePolicy 重置为默认运行时配额策略（同一事务写审计）。
func (svc Service) ResetAdminRuntimePolicy(actorIDs ...string) (settingsdto.RuntimePolicySetting, error) {
	actor := optionalActor(actorIDs)
	if actor != "" {
		return svc.saveAdminRuntimePolicyWithAction(settingsservice.DefaultRuntimePolicy(), actor, "settings.runtime_policy.reset", "重置运行时策略")
	}
	return svc.SaveAdminRuntimePolicy(settingsservice.DefaultRuntimePolicy())
}

func (svc Service) saveAdminRuntimePolicyWithAction(input settingsdto.RuntimePolicySetting, actor, action, summary string) (settingsdto.RuntimePolicySetting, error) {
	saved, err := svc.updateSettingsAudited(actor, action, summary, func(_ *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error {
		current.Private.Runtime = settingsservice.NormalizeRuntimePolicy(input)
		return nil
	})
	if err != nil {
		return settingsdto.RuntimePolicySetting{}, err
	}
	return saved.Private.Runtime, nil
}

func (svc Service) normalizePayment(value settingsdto.PrivatePaymentSetting) settingsdto.PrivatePaymentSetting {
	if svc.deps.NormalizePayment != nil {
		return svc.deps.NormalizePayment(value)
	}
	return settingsservice.NormalizePrivatePaymentSetting(value, nil)
}

func (svc Service) normalizeSettings(settings settingsdto.Settings[settingsdto.ChannelConfig]) settingsdto.Settings[settingsdto.ChannelConfig] {
	settings.Private = settingsservice.NormalizePrivateSetting(settings.Private, svc.normalizePayment)
	settings.Public = settingsservice.NormalizePublicSetting(settings.Public)
	return settings
}

func (svc Service) refreshLogCleanup() {
	if svc.deps.RefreshLogCleanup != nil {
		svc.deps.RefreshLogCleanup()
	}
}

func (svc Service) loadChannels(tx *gorm.DB) ([]settingsdto.ChannelConfig, error) {
	if svc.deps.Channels == nil {
		return []settingsdto.ChannelConfig{}, nil
	}
	channels, err := svc.deps.Channels.ListChannels(tx)
	if err != nil {
		return nil, err
	}
	if channels == nil {
		channels = []settingsdto.ChannelConfig{}
	}
	return channels, nil
}

func (svc Service) loadHydratedChannels(tx *gorm.DB) ([]settingsdto.ChannelConfig, error) {
	channels, err := svc.loadChannels(tx)
	if err != nil {
		return nil, err
	}
	if svc.deps.Channels == nil {
		return channels, nil
	}
	hydrated, err := svc.deps.Channels.HydrateChannels(tx, channels)
	if err != nil {
		return nil, err
	}
	if hydrated == nil {
		hydrated = []settingsdto.ChannelConfig{}
	}
	return hydrated, nil
}

func (svc Service) attachInventoryStats(tx *gorm.DB, channels []settingsdto.ChannelConfig) error {
	if svc.deps.Channels == nil {
		return nil
	}
	return svc.deps.Channels.AttachInventoryStats(tx, channels)
}

// saveSettings 持久化 public/private 聚合配置（存储配置已由 storage 模块自治，不在此行）。
func (svc Service) saveSettings(tx *gorm.DB, settings settingsdto.Settings[settingsdto.ChannelConfig], now string) (settingsdto.Settings[settingsdto.ChannelConfig], error) {
	return settingsrepository.SaveSettings(tx, settings, now)
}

// updateSettingsAudited 在单事务内加锁读取当前配置、应用分区 patch、保存并写管理员审计；
// 读改写全部在同一事务内完成，避免不同分区/同分区并发保存互相覆盖，任一步失败整体回滚。
func (svc Service) updateSettingsAudited(actor, action, summary string, mutate func(tx *gorm.DB, current *settingsdto.Settings[settingsdto.ChannelConfig]) error) (settingsdto.Settings[settingsdto.ChannelConfig], error) {
	var saved settingsdto.Settings[settingsdto.ChannelConfig]
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		current, err := settingsrepository.GetSettingsLocked[settingsdto.ChannelConfig](tx)
		if err != nil {
			return err
		}
		current = svc.normalizeSettings(current)
		if err := mutate(tx, &current); err != nil {
			return err
		}
		current = svc.normalizeSettings(current)
		result, err := settingsrepository.SaveSettings(tx, current, kernel.Now())
		if err != nil {
			return err
		}
		saved = result
		if actor != "" {
			return audit.AppendAdminAudit(tx, actor, action, "system_setting", string(settingsdto.SettingKeyPrivate), summary, nil)
		}
		return nil
	})
	if err != nil {
		return settingsdto.Settings[settingsdto.ChannelConfig]{}, err
	}
	return saved, nil
}
