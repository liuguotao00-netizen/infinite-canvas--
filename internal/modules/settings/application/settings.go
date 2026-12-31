package application

import (
	"strings"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

// requireAdminActor 校验管理端写操作必须携带显式操作者身份；为空时直接按 403 拒绝，禁止跳过审计。
func requireAdminActor(actorID string) (string, error) {
	actor := strings.TrimSpace(actorID)
	if actor == "" {
		return "", kernel.NewBusinessError(kernel.ReasonForbidden, "缺少操作者身份")
	}
	return actor, nil
}

// PublicSettings 返回站点公开配置；匿名接口永不下发任何系统渠道信息，channels 固定返回 []。
func (svc Service) PublicSettings() (settingsdto.PublicSetting, error) {
	settings, err := settingsrepository.GetSettings(svc.store)
	if err != nil {
		return settingsdto.PublicSetting{}, err
	}
	settings = svc.normalizeSettings(settings)
	settings.Public = settingsservice.NormalizePublicProjection(settings.Public)
	features, err := publicFeatureAvailability(svc.store)
	if err != nil {
		return settingsdto.PublicSetting{}, err
	}
	settings.Public.Features = features
	settings.Public.GenerationPolicy = svc.publicGenerationPolicy()
	return settings.Public, nil
}

// AdminPublicSettings 返回管理端公开配置子域纯粹 4 键视图（GET /api/admin/settings/public）。
func (svc Service) AdminPublicSettings() (settingsdto.AdminPublicSettingsPayload, error) {
	public, err := svc.PublicSettings()
	if err != nil {
		return settingsdto.AdminPublicSettingsPayload{}, err
	}
	return settingsdto.AdminPublicSettingsPayload{
		ModelChannel: public.ModelChannel,
		Auth:         public.Auth,
		Site:         public.Site,
		Features:     public.Features,
	}, nil
}

// AdminBasicSettings 返回管理端基础设置子域脱敏视图（GET /api/admin/settings/basic）。
func (svc Service) AdminBasicSettings() (settingsdto.AdminBasicSettingsPayload, error) {
	settings, err := settingsrepository.GetSettings(svc.store)
	if err != nil {
		return settingsdto.AdminBasicSettingsPayload{}, err
	}
	hidden := settingsservice.HidePrivateSecrets(svc.normalizeSettings(settings))
	return settingsdto.AdminBasicSettingsPayload{
		Auth: settingsdto.AdminBasicAuthSetting{
			AllowRegister: hidden.Public.Auth.AllowRegister,
			Legal:         hidden.Public.Auth.Legal,
		},
		APILog: hidden.Private.APILog,
	}, nil
}

// AdminPaymentSettings 返回管理端支付设置子域视图（GET /api/admin/settings/payment）。
func (svc Service) AdminPaymentSettings() (settingsdto.PrivatePaymentSetting, error) {
	return svc.PaymentSettings()
}

// AdminSmsSettings 返回管理端短信登录设置子域脱敏视图（GET /api/admin/settings/sms）。
func (svc Service) AdminSmsSettings() (settingsdto.AdminSmsSettingsPayload, error) {
	settings, err := settingsrepository.GetSettings(svc.store)
	if err != nil {
		return settingsdto.AdminSmsSettingsPayload{}, err
	}
	hidden := settingsservice.HidePrivateSecrets(svc.normalizeSettings(settings))
	return settingsdto.AdminSmsSettingsPayload{
		Enabled: hidden.Public.Auth.Sms.Enabled,
		Sms:     hidden.Private.Auth.Sms,
	}, nil
}

// AdminSiteSettings 读取首页走马灯配置。
func (svc Service) AdminSiteSettings() (settingsdto.PublicSiteSetting, error) {
	settings, err := settingsrepository.GetSettings(svc.store)
	if err != nil {
		return settingsdto.PublicSiteSetting{}, err
	}
	return settingsservice.NormalizeSiteSetting(settings.Public.Site), nil
}

// SaveAdminSiteSettings 只更新传入的站点配置项，未传入的部分保持原样；强制校验操作者并同事务写审计。
func (svc Service) SaveAdminSiteSettings(actorID string, site settingsdto.PublicSiteSetting) (settingsdto.PublicSiteSetting, error) {
	saved, err := svc.mutateSettingsAudited(actorID, "settings.site.update", "site", "保存站点设置", func(current *settingsdto.Settings) error {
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
// 用户访问开关与站点展示保持原样；返回纯粹 4 键管理端子域视图且永不下发系统渠道信息。
func (svc Service) SaveAdminPublicSettings(actorID string, public settingsdto.AdminPublicSettingsPayload) (settingsdto.AdminPublicSettingsPayload, error) {
	saved, err := svc.updateSettingsAudited(actorID, "settings.public.update", "public", "保存公开设置", func(tx *gorm.DB, current *settingsdto.Settings) error {
		input := public.ModelChannel
		modelChannel := &current.Public.ModelChannel
		modelChannel.SystemPrompt = input.SystemPrompt
		modelChannel.SystemPrompts = input.SystemPrompts
		current.Public = settingsservice.NormalizePublicProjection(current.Public)
		features, err := publicFeatureAvailability(tx)
		if err != nil {
			return err
		}
		current.Public.Features = features
		return nil
	})
	if err != nil {
		return settingsdto.AdminPublicSettingsPayload{}, err
	}
	return settingsdto.AdminPublicSettingsPayload{
		ModelChannel: saved.Public.ModelChannel,
		Auth:         saved.Public.Auth,
		Site:         saved.Public.Site,
		Features:     saved.Public.Features,
	}, nil
}

// SaveAdminBasicSettings 更新基础设置（访问开关、登录协议与 AI 日志）并返回规范化后的本域最小 DTO。
func (svc Service) SaveAdminBasicSettings(actorID string, input settingsdto.AdminBasicSettingsPayload) (settingsdto.AdminBasicSettingsPayload, error) {
	actor, err := requireAdminActor(actorID)
	if err != nil {
		return settingsdto.AdminBasicSettingsPayload{}, err
	}
	// 先校验原始请求值，禁止用默认化掩盖非法 cron/非正数保留天数。
	if err := settingsservice.ValidateAPILogCleanupSetting(input.APILog.Cleanup); err != nil {
		return settingsdto.AdminBasicSettingsPayload{}, err
	}
	result, err := svc.mutateSettingsAudited(actor, "settings.basic.update", "basic", "保存基础设置", func(current *settingsdto.Settings) error {
		current.Private.APILog = input.APILog
		current.Public.Auth.AllowRegister = input.Auth.AllowRegister
		current.Public.Auth.Legal = input.Auth.Legal
		return nil
	})
	if err != nil {
		return settingsdto.AdminBasicSettingsPayload{}, err
	}
	svc.refreshLogCleanup()
	hidden := settingsservice.HidePrivateSecrets(result)
	return settingsdto.AdminBasicSettingsPayload{
		Auth: settingsdto.AdminBasicAuthSetting{
			AllowRegister: hidden.Public.Auth.AllowRegister,
			Legal:         hidden.Public.Auth.Legal,
		},
		APILog: hidden.Private.APILog,
	}, nil
}

// SaveAdminSmsSettings 仅更新短信登录（公开开关与私有厂商/策略配置）并返回脱敏后的本域最小 DTO；
// 厂商 AccessKeySecret 加密落库，未传入新密钥时保留既有密文。
func (svc Service) SaveAdminSmsSettings(actorID string, input settingsdto.AdminSmsSettingsPayload) (settingsdto.AdminSmsSettingsPayload, error) {
	result, err := svc.mutateSettingsAudited(actorID, "settings.sms.update", "sms", "保存短信登录设置", func(current *settingsdto.Settings) error {
		previous := *current
		current.Public.Auth.Sms.Enabled = input.Enabled
		current.Private.Auth.Sms = input.Sms
		return settingsservice.KeepPrivateSmsSecrets(current, previous)
	})
	if err != nil {
		return settingsdto.AdminSmsSettingsPayload{}, err
	}
	hidden := settingsservice.HidePrivateSecrets(result)
	return settingsdto.AdminSmsSettingsPayload{
		Enabled: hidden.Public.Auth.Sms.Enabled,
		Sms:     hidden.Private.Auth.Sms,
	}, nil
}

// SaveAdminPaymentSettings 保存销售开关与结算汇率并返回归一化后的支付设置；渠道密钥走支付渠道配置接口。
func (svc Service) SaveAdminPaymentSettings(actorID string, input settingsdto.PrivatePaymentSetting) (settingsdto.PrivatePaymentSetting, error) {
	actor, err := requireAdminActor(actorID)
	if err != nil {
		return settingsdto.PrivatePaymentSetting{}, err
	}
	incoming := svc.normalizePayment(input)
	if incoming.UsdCnyRate != "" {
		if _, err := settingsservice.ParseUSDCnyRateMicros(incoming.UsdCnyRate); err != nil {
			return settingsdto.PrivatePaymentSetting{}, kernel.BadRequest(err.Error())
		}
	}
	result, err := svc.mutateSettingsAudited(actor, "settings.payment.update", "payment", "保存支付设置", func(current *settingsdto.Settings) error {
		current.Private.Payment.Membership = incoming.Membership
		current.Private.Payment.Storage = incoming.Storage
		current.Private.Payment.DefaultCurrency = incoming.DefaultCurrency
		current.Private.Payment.UsdCnyRate = incoming.UsdCnyRate
		return nil
	})
	if err != nil {
		return settingsdto.PrivatePaymentSetting{}, err
	}
	return settingsservice.HidePrivateSecrets(result).Private.Payment, nil
}

// RuntimePolicy 返回归一化后的运行时配额策略。
func (svc Service) RuntimePolicy() (settingsdto.RuntimePolicySetting, error) {
	settings, err := settingsrepository.GetSettings(svc.store)
	if err != nil {
		return settingsdto.RuntimePolicySetting{}, err
	}
	return settingsservice.NormalizeRuntimePolicy(settings.Private.Runtime), nil
}

// SaveAdminRuntimePolicy 保存运行时配额策略并写审计。
func (svc Service) SaveAdminRuntimePolicy(actorID string, input settingsdto.RuntimePolicySetting) (settingsdto.RuntimePolicySetting, error) {
	return svc.saveAdminRuntimePolicyWithAction(input, actorID, "settings.runtime_policy.update", "保存运行时策略")
}

// ResetAdminRuntimePolicy 重置为默认运行时配额策略（同一事务写审计）。
func (svc Service) ResetAdminRuntimePolicy(actorID string) (settingsdto.RuntimePolicySetting, error) {
	return svc.saveAdminRuntimePolicyWithAction(settingsservice.DefaultRuntimePolicy(), actorID, "settings.runtime_policy.reset", "重置运行时策略")
}

func (svc Service) saveAdminRuntimePolicyWithAction(input settingsdto.RuntimePolicySetting, actor, action, summary string) (settingsdto.RuntimePolicySetting, error) {
	saved, err := svc.mutateSettingsAudited(actor, action, "runtime_policy", summary, func(current *settingsdto.Settings) error {
		current.Private.Runtime = settingsservice.NormalizeRuntimePolicy(input)
		return nil
	})
	if err != nil {
		return settingsdto.RuntimePolicySetting{}, err
	}
	return saved.Private.Runtime, nil
}

func publicFeatureAvailability(db *gorm.DB) (settingsdto.PublicFeatureAvailability, error) {
	features, err := settingsservice.GetFeatureAvailability(db)
	if err != nil {
		return settingsdto.PublicFeatureAvailability{}, err
	}
	return settingsdto.PublicFeatureAvailability{
		CreditsEnabled:              features.CreditsEnabled,
		FrontendModelsEnabled:       features.FrontendModelsEnabled,
		PluginCenterEnabled:         features.PluginCenterEnabled,
		SystemPluginsVisibleToUsers: features.SystemPluginsVisibleToUsers,
		LocalBridgeEnabled:          features.LocalBridgeEnabled,
	}, nil
}

func (svc Service) normalizePayment(value settingsdto.PrivatePaymentSetting) settingsdto.PrivatePaymentSetting {
	if svc.deps.NormalizePayment != nil {
		return svc.deps.NormalizePayment(value)
	}
	return settingsservice.NormalizePrivatePaymentSetting(value, nil)
}

func (svc Service) normalizeSettings(settings settingsdto.Settings) settingsdto.Settings {
	settings.Private = settingsservice.NormalizePrivateSetting(settings.Private, svc.normalizePayment)
	settings.Public = settingsservice.NormalizePublicSetting(settings.Public)
	return settings
}

func (svc Service) refreshLogCleanup() {
	if svc.deps.RefreshLogCleanup != nil {
		svc.deps.RefreshLogCleanup()
	}
}

func (svc Service) publicGenerationPolicy() settingsdto.PublicGenerationPolicy {
	if svc.deps.PublicGenerationPolicy != nil {
		return svc.deps.PublicGenerationPolicy()
	}
	return settingsdto.PublicGenerationPolicy{}
}

// mutateSettingsAudited 面向无需在回调中额外查询 DB 的纯内存分区配置修改，复用统一事务加锁与审计逻辑。
func (svc Service) mutateSettingsAudited(actorID, action, targetID, summary string, mutate func(current *settingsdto.Settings) error) (settingsdto.Settings, error) {
	return svc.saveSettingsAudited(actorID, action, targetID, summary, nil, mutate)
}

// updateSettingsAudited 在单事务内加锁读取当前配置、应用分区 patch、保存并强制写管理员审计；
// 操作者 ID 为空直接返回 403，读改写与审计全部在同一事务内完成，任一步失败整体回滚。
func (svc Service) updateSettingsAudited(actorID, action, targetID, summary string, mutate func(tx *gorm.DB, current *settingsdto.Settings) error) (settingsdto.Settings, error) {
	return svc.saveSettingsAudited(actorID, action, targetID, summary, mutate, nil)
}

func (svc Service) saveSettingsAudited(
	actorID, action, targetID, summary string,
	mutateWithTx func(tx *gorm.DB, current *settingsdto.Settings) error,
	mutatePure func(current *settingsdto.Settings) error,
) (settingsdto.Settings, error) {
	actor, err := requireAdminActor(actorID)
	if err != nil {
		return settingsdto.Settings{}, err
	}
	var saved settingsdto.Settings
	err = svc.store.Transaction(func(tx *gorm.DB) error {
		current, err := settingsrepository.GetSettingsLocked(tx)
		if err != nil {
			return err
		}
		current = svc.normalizeSettings(current)
		if mutateWithTx != nil {
			if err := mutateWithTx(tx, &current); err != nil {
				return err
			}
		} else if mutatePure != nil {
			if err := mutatePure(&current); err != nil {
				return err
			}
		}
		current = svc.normalizeSettings(current)
		result, err := settingsrepository.SaveSettings(tx, current, kernel.Now())
		if err != nil {
			return err
		}
		saved = result
		return audit.AppendAdminAudit(tx, actor, action, "system_setting", targetID, summary, nil)
	})
	if err != nil {
		return settingsdto.Settings{}, err
	}
	return saved, nil
}
