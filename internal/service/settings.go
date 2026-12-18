package service

import (
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func PublicSettings() (model.PublicSetting, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.PublicSetting{}, err
	}
	settings = normalizeSettings(settings)
	settings, err = AttachSystemChannels(settings)
	if err != nil {
		return model.PublicSetting{}, err
	}
	channels, hydrateErr := hydrateChannelsFromChannelModels(settings.Private.Channels)
	if hydrateErr != nil {
		return model.PublicSetting{}, hydrateErr
	}
	settings.Private.Channels = channels
	settings.Public = restrictPublicCatalogToChannels(settings.Public, channels)
	settings.Public.ModelChannel.Channels = publicChannelInfos(settings.Private.Channels)
	features, err := GetFeatureAvailability()
	if err != nil {
		return model.PublicSetting{}, err
	}
	settings.Public.Features = model.PublicFeatureAvailability{
		CustomChannelsEnabled:       features.CustomChannelsEnabled,
		CreditsEnabled:              features.CreditsEnabled,
		FrontendModelsEnabled:       features.FrontendModelsEnabled,
		PluginCenterEnabled:         features.PluginCenterEnabled,
		SystemPluginsVisibleToUsers: features.SystemPluginsVisibleToUsers,
	}
	return settings.Public, nil
}

// UserCanUseRemoteModelChannel 登录用户默认可使用云端渠道。
func UserCanUseRemoteModelChannel(user model.AuthUser) bool {
	return user.ID != "" && user.Role != model.UserRoleGuest
}

// UserCanUseLocalModelChannel 仅当用户开启本地直连权限时可用（管理员不豁免）。
func UserCanUseLocalModelChannel(user model.AuthUser) bool {
	return user.ID != "" && user.Role != model.UserRoleGuest && user.AllowCustomChannel
}

func AdminSettings() (AdminSettingsView, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return AdminSettingsView{}, err
	}
	settings = normalizeSettings(settings)
	settings, err = AttachSystemChannels(settings)
	if err != nil {
		return AdminSettingsView{}, err
	}
	if err := AttachChannelModelInventoryStats(settings.Private.Channels); err != nil {
		return AdminSettingsView{}, err
	}
	backfillStorageTestState(&settings)
	return adminSettingsViewFromModel(hidePrivateAPIKeys(settings)), nil
}

// AdminSiteSettings 读取首页走马灯配置。
func AdminSiteSettings() (model.PublicSiteSetting, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.PublicSiteSetting{}, err
	}
	return normalizeSiteSetting(settings.Public.Site), nil
}

// SaveAdminSiteSettings 只更新传入的站点配置项，未传入的部分保持原样。
func SaveAdminSiteSettings(site model.PublicSiteSetting) (model.PublicSiteSetting, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.PublicSiteSetting{}, err
	}
	if site.HomeBanners != nil {
		settings.Public.Site.HomeBanners = site.HomeBanners
	}
	settings = normalizeSettings(settings)
	if _, err := saveSettings(settings, now()); err != nil {
		return model.PublicSiteSetting{}, err
	}
	return settings.Public.Site, nil
}

// SaveAdminPublicSettings 只更新公开配置页负责的字段（默认模型、提示词等），
// 用户访问开关与站点展示保持原样。模型库存与售价真相在 channel_models。
func SaveAdminPublicSettings(public model.PublicSetting) (model.PublicSetting, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.PublicSetting{}, err
	}
	settings = normalizeSettings(settings)
	current := &settings.Public.ModelChannel
	input := public.ModelChannel
	current.DefaultModel = input.DefaultModel
	current.DefaultImageModel = input.DefaultImageModel
	current.DefaultVideoModel = input.DefaultVideoModel
	current.DefaultTextModel = input.DefaultTextModel
	current.DefaultAudioModel = input.DefaultAudioModel
	current.StreamImages = input.StreamImages
	current.ResponseFormatB64Json = input.ResponseFormatB64Json
	current.CodexCli = input.CodexCli
	current.VideoGenerateAudio = input.VideoGenerateAudio
	current.CanvasImageCount = input.CanvasImageCount
	current.SystemPrompt = input.SystemPrompt
	current.SystemPrompts = input.SystemPrompts
	settings = normalizeSettings(settings)
	channels, err := LoadSystemChannels()
	if err != nil {
		return model.PublicSetting{}, err
	}
	channels, err = hydrateChannelsFromChannelModels(channels)
	if err != nil {
		return model.PublicSetting{}, err
	}
	settings.Public = restrictPublicCatalogToChannels(settings.Public, channels)
	settings.Public.ModelChannel.Channels = publicChannelInfos(channels)
	result, err := saveSettings(settings, now())
	if err != nil {
		return model.PublicSetting{}, err
	}
	return result.Public, nil
}

// SaveAdminBasicSettings 更新基础设置：访问开关、登录与 AI 日志。
func SaveAdminBasicSettings(input AdminBasicSettingsInput) (AdminSettingsView, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return AdminSettingsView{}, err
	}
	saved = normalizeSettings(saved)
	settings := saved
	settings.Private.APILog = input.Private.APILog
	settings.Public.Auth.AllowRegister = input.Public.Auth.AllowRegister
	settings.Public.Auth.Legal = input.Public.Auth.Legal
	settings = normalizeSettings(settings)
	if err := validateAPILogCleanupSetting(settings.Private.APILog.Cleanup); err != nil {
		return AdminSettingsView{}, err
	}
	keepPrivateAuthSecrets(&settings, saved)
	result, err := saveSettings(settings, now())
	if err == nil {
		RefreshAPICallLogCleanupScheduler()
	}
	return adminSettingsViewFromModel(hidePrivateAPIKeys(result)), err
}

// SaveAdminStorageSettings 只更新存储设置。
func SaveAdminStorageSettings(input AdminStorageSettingsInput) (AdminSettingsView, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return AdminSettingsView{}, err
	}
	saved = normalizeSettings(saved)
	settings := saved
	incoming := normalizePrivateStorageSetting(input.Private.Storage)
	incoming.Providers = hardCutPrivateStorageProviders(incoming.Providers)
	settings.Private.Storage = incoming
	keepPrivateStorageSecrets(&settings, saved)
	incoming = settings.Private.Storage
	incoming.Mode = storageEffectiveMode(incoming)
	if err := validateEnabledStorageProviderTypes(incoming.Providers); err != nil {
		return AdminSettingsView{}, err
	}
	if err := validateAdminStorageSettings(incoming); err != nil {
		return AdminSettingsView{}, err
	}
	settings.Private.Storage = incoming
	settings = normalizeSettings(settings)
	for i := range settings.Private.Storage.Providers {
		// 测试凭证只保存在 storage_locations，不随 provider 配置持久化。
		settings.Private.Storage.Providers[i].TestedAt = ""
		settings.Private.Storage.Providers[i].TestedDigest = ""
	}
	result, err := saveSettings(settings, now())
	if err == nil {
		RefreshStorageCapacityScheduler()
		if syncErr := syncPlatformStorageLocation(settings.Private.Storage); syncErr != nil {
			return AdminSettingsView{}, syncErr
		}
		backfillStorageTestState(&result)
	}
	return adminSettingsViewFromModel(hidePrivateAPIKeys(result)), err
}

// SaveAdminChannelSettings 只更新模型渠道（写 model_channels）。
func SaveAdminChannelSettings(input AdminChannelSettingsInput) (AdminSettingsView, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return AdminSettingsView{}, err
	}
	saved = normalizeSettings(saved)
	saved, err = AttachSystemChannels(saved)
	if err != nil {
		return AdminSettingsView{}, err
	}
	settings := saved
	settings.Private.Channels = input.Private.Channels
	settings = normalizeSettings(settings)
	for i := range settings.Private.Channels {
		// 库存真相在 channel_models；保存渠道时忽略表单 models，避免覆盖。
		settings.Private.Channels[i].Models = nil
	}
	keepPrivateAPIKeys(&settings, saved)
	if err := repository.ReplaceModelChannels(settings.Private.Channels); err != nil {
		return AdminSettingsView{}, err
	}
	for _, channel := range settings.Private.Channels {
		if channel.MediaTransport != nil {
			if err := saveChannelMediaTransportSetting(channel.ID, channel.MediaTransport); err != nil {
				return AdminSettingsView{}, err
			}
		} else {
			if err := saveChannelMediaTransportSetting(channel.ID, nil); err != nil {
				return AdminSettingsView{}, err
			}
		}
		if err := refreshChannelModelsCache(channel.ID); err != nil {
			return AdminSettingsView{}, err
		}
	}
	hydrated, err := LoadSystemChannels()
	if err != nil {
		return AdminSettingsView{}, err
	}
	_ = AttachChannelModelInventoryStats(hydrated)
	settings.Private.Channels = hydrated
	settings.Public.ModelChannel.Channels = publicChannelInfos(settings.Private.Channels)
	result, err := saveSettings(settings, now())
	if err != nil {
		return adminSettingsViewFromModel(hidePrivateAPIKeys(result)), err
	}
	result.Private.Channels = settings.Private.Channels
	return adminSettingsViewFromModel(hidePrivateAPIKeys(result)), nil
}

func SaveSettings(input AdminSettingsInput) (AdminSettingsView, error) {
	settings := adminSettingsModelFromInput(input)
	saved, err := repository.GetSettings()
	if err != nil {
		return AdminSettingsView{}, err
	}
	saved = normalizeSettings(saved)
	saved, err = AttachSystemChannels(saved)
	if err != nil {
		return AdminSettingsView{}, err
	}
	// 公开配置与站点展示由独立的公开配置模块维护，系统设置保存时只更新私有配置。
	settings.Public = saved.Public
	// 渠道只走 SaveAdminChannelSettings / model_channels，通用 SaveSettings 不改渠道。
	settings.Private.Channels = saved.Private.Channels
	settings = normalizeSettings(settings)
	if err := validateAPILogCleanupSetting(settings.Private.APILog.Cleanup); err != nil {
		return AdminSettingsView{}, err
	}
	keepPrivateAPIKeys(&settings, saved)
	keepPrivateAuthSecrets(&settings, saved)
	keepPrivateStorageSecrets(&settings, saved)
	if err := validateEnabledStorageProviderTypes(settings.Private.Storage.Providers); err != nil {
		return AdminSettingsView{}, err
	}
	if err := validateAdminStorageSettings(settings.Private.Storage); err != nil {
		return AdminSettingsView{}, err
	}
	result, err := saveSettings(settings, now())
	if err == nil {
		RefreshStorageCapacityScheduler()
		RefreshAPICallLogCleanupScheduler()
		if syncErr := syncPlatformStorageLocation(settings.Private.Storage); syncErr != nil {
			return AdminSettingsView{}, syncErr
		}
	}
	result.Private.Channels = settings.Private.Channels
	return adminSettingsViewFromModel(hidePrivateAPIKeys(result)), err
}

// AdminTestChannelModel is removed; use TestAdminChannelModel with channel inventory rows.

func normalizeSettings(settings model.Settings) model.Settings {
	settings.Private = normalizePrivateSetting(settings.Private)
	settings.Public = normalizePublicSetting(settings.Public)
	return settings
}

func currentNormalizedSettings() (model.Settings, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	return normalizeSettings(settings), nil
}

func normalizePublicSetting(setting model.PublicSetting) model.PublicSetting {
	return normalizePublicSettingFields(setting)
}

func DefaultSystemPrompts() model.SystemPromptSetting {
	return model.SystemPromptSetting{
		Image:    "",
		Video:    "",
		Text:     "",
		Workflow: "",
		WorkflowAgent: `你是一个用于创建图片创作工作流的产品设计助理。请根据用户需求输出严格 JSON，不要输出 Markdown。
目标：把用户的自然语言需求整理为一个可复用的图片生成工作流。
要求：
1. 工作流必须面向同类型批量创作，变量字段要少而明确。
2. 变量名使用 snake_case，label 使用中文。
3. promptTemplate 必须使用 {{variable_name}} 引用变量。
4. 如果用户需要"多张、系列、组图、文章配图、海报组、写真组、方案集"，mode 使用 multi_image_series；否则使用 single_image。
5. config 只输出必要配置，apiMode 可为 responses、images 或 chat。
6. variables 支持 text、textarea、number、select、boolean。
7. select 类型的 options 必须是字符串数组。
8. 多图工作流必须输出 seriesConfig，用于先生成多条图片提示词草稿。
9. 输出 JSON 结构：
{
  "name": "工作流名称",
  "category": "分类",
  "description": "一句话描述",
  "mode": "single_image",
  "variables": [
    {"key":"product_name","label":"产品名称","type":"text","required":true,"defaultValue":"","options":[]}
  ],
  "config": {
    "promptTemplate": "生成提示词模板",
    "systemPrompt": "系统提示词，可空",
    "model": "",
    "apiMode": "responses",
    "size": "auto",
    "quality": "auto",
    "count": "1",
    "outputFormat": "png",
    "timeout": 600
  },
  "seriesConfig": {
    "targetCount": "4",
    "promptInstruction": "多图拆分规则，可空",
    "reviewRequired": true,
    "concurrency": "3"
  },
  "warnings": []
}`,
	}
}

func DefaultSiteHomeBanners() []model.SiteHomeBanner {
	return []model.SiteHomeBanner{
		{ImageURL: "/banners/88.webp", Alt: "没烦恼创作 1", Enabled: true},
		{ImageURL: "/banners/metaso.png", Alt: "没烦恼创作 2", Enabled: true},
	}
}

// normalizeSiteSetting 规整首页走马灯；
// HomeBanners 为 nil 表示从未配置过，使用内置默认值，显式保存空数组则表示清空。
// 旧 JSON 中的 announcements 字段在反序列化时被忽略。
func normalizeSiteSetting(setting model.PublicSiteSetting) model.PublicSiteSetting {
	if setting.HomeBanners == nil {
		setting.HomeBanners = DefaultSiteHomeBanners()
	} else {
		banners := make([]model.SiteHomeBanner, 0, len(setting.HomeBanners))
		for _, item := range setting.HomeBanners {
			imageURL := strings.TrimSpace(item.ImageURL)
			if imageURL == "" {
				continue
			}
			banners = append(banners, model.SiteHomeBanner{
				ImageURL: imageURL,
				VideoURL: strings.TrimSpace(item.VideoURL),
				LinkURL:  strings.TrimSpace(item.LinkURL),
				Alt:      strings.TrimSpace(item.Alt),
				Enabled:  item.Enabled,
			})
		}
		setting.HomeBanners = banners
	}
	return setting
}

func normalizePublicSettingFields(setting model.PublicSetting) model.PublicSetting {
	setting.Site = normalizeSiteSetting(setting.Site)
	if setting.ModelChannel.Channels == nil {
		setting.ModelChannel.Channels = []model.PublicModelChannelInfo{}
	}
	if strings.TrimSpace(setting.ModelChannel.SystemPrompts.Image) == "" {
		setting.ModelChannel.SystemPrompts.Image = DefaultSystemPrompts().Image
	}
	if strings.TrimSpace(setting.ModelChannel.SystemPrompts.Video) == "" {
		setting.ModelChannel.SystemPrompts.Video = DefaultSystemPrompts().Video
	}
	if strings.TrimSpace(setting.ModelChannel.SystemPrompts.Text) == "" {
		setting.ModelChannel.SystemPrompts.Text = DefaultSystemPrompts().Text
	}
	if strings.TrimSpace(setting.ModelChannel.SystemPrompts.Workflow) == "" {
		setting.ModelChannel.SystemPrompts.Workflow = DefaultSystemPrompts().Workflow
	}
	if strings.TrimSpace(setting.ModelChannel.SystemPrompts.WorkflowAgent) == "" {
		setting.ModelChannel.SystemPrompts.WorkflowAgent = DefaultSystemPrompts().WorkflowAgent
	}
	setting.Auth = normalizePublicAuthSetting(setting.Auth)
	return setting
}

// restrictPublicCatalogToChannels 用已装载的渠道库存收口默认模型。
func restrictPublicCatalogToChannels(setting model.PublicSetting, channels []model.ModelChannel) model.PublicSetting {
	setting.ModelChannel.DefaultTextModel = repairDefaultModel(setting.ModelChannel.DefaultTextModel, modelsWithCapability(channels, "text"), nil)
	setting.ModelChannel.DefaultImageModel = repairDefaultModel(setting.ModelChannel.DefaultImageModel, modelsWithCapability(channels, "image"), nil)
	setting.ModelChannel.DefaultVideoModel = repairDefaultModel(setting.ModelChannel.DefaultVideoModel, modelsWithCapability(channels, "video"), nil)
	setting.ModelChannel.DefaultAudioModel = repairDefaultModel(setting.ModelChannel.DefaultAudioModel, modelsWithCapability(channels, "audio"), nil)
	setting.ModelChannel.DefaultModel = repairDefaultModel(setting.ModelChannel.DefaultModel, modelsWithCapability(channels, "text"), nil)
	return setting
}

func modelsWithCapability(channels []model.ModelChannel, capability string) []string {
	capability = strings.ToLower(strings.TrimSpace(capability))
	out := []string{}
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		for _, key := range channel.Models {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			got := ""
			if channel.ModelCapabilities != nil {
				got = strings.ToLower(strings.TrimSpace(channel.ModelCapabilities[key]))
			}
			if got == capability {
				out = append(out, key)
			}
		}
	}
	return uniqueModelNames(out)
}

func normalizePrivateSetting(setting model.PrivateSetting) model.PrivateSetting {
	if setting.Channels == nil {
		setting.Channels = []model.ModelChannel{}
	}
	setting.APILog = normalizeAPILogSetting(setting.APILog)
	setting.Storage = normalizePrivateStorageSetting(setting.Storage)
	setting.Runtime = normalizeRuntimePolicy(setting.Runtime)
	setting.Auth.Sms = normalizeSmsAuthSetting(setting.Auth.Sms)
	setting.Payment = normalizePrivatePaymentSetting(setting.Payment)
	for i := range setting.Channels {
		setting.Channels[i] = normalizeModelChannel(setting.Channels[i])
	}
	return setting
}

func hidePrivateAPIKeys(settings model.Settings) model.Settings {
	for i := range settings.Private.Channels {
		settings.Private.Channels[i].APIKey = ""
		settings.Private.Channels[i].UploadAPIKey = ""
	}
	for i := range settings.Private.Storage.Providers {
		provider := &settings.Private.Storage.Providers[i]
		if provider.SecretError != "" {
			provider.HasSecretAccessKey = false
			provider.HasSessionToken = false
		} else {
			provider.HasSecretAccessKey = strings.TrimSpace(provider.SecretAccessKey) != ""
			provider.HasSessionToken = strings.TrimSpace(provider.SessionToken) != ""
		}
		provider.SecretAccessKey = ""
		provider.SessionToken = ""
	}
	return hidePrivateSmsSecrets(settings)
}

func keepPrivateAuthSecrets(settings *model.Settings, saved model.Settings) {
	keepPrivateSmsSecrets(settings, saved)
}

type safeMessageError struct {
	message string
}

func (err safeMessageError) Error() string {
	return err.message
}

func (err safeMessageError) SafeMessage() string {
	return err.message
}
