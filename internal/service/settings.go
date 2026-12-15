package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"github.com/google/uuid"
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
		CustomChannelsEnabled: features.CustomChannelsEnabled,
		CreditsEnabled:        features.CreditsEnabled,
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

func AdminSettings() (model.Settings, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	settings = normalizeSettings(settings)
	settings, err = AttachSystemChannels(settings)
	if err != nil {
		return model.Settings{}, err
	}
	if err := AttachChannelModelInventoryStats(settings.Private.Channels); err != nil {
		return model.Settings{}, err
	}
	return hidePrivateAPIKeys(settings), nil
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
	if _, err := repository.SaveSettings(settings, now()); err != nil {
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
	current.NodeRegenerateBehavior = input.NodeRegenerateBehavior
	current.SystemPrompt = input.SystemPrompt
	current.SystemPrompts = input.SystemPrompts
	if public.PluginCenterEnabled != nil {
		settings.Public.PluginCenterEnabled = public.PluginCenterEnabled
	}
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
	result, err := repository.SaveSettings(settings, now())
	if err != nil {
		return model.PublicSetting{}, err
	}
	return result.Public, nil
}

// SaveAdminBasicSettings 更新基础设置：访问开关、登录与 AI 日志。
func SaveAdminBasicSettings(input model.Settings) (model.Settings, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	saved = normalizeSettings(saved)
	settings := saved
	settings.Private.AILog = input.Private.AILog
	settings.Public.Auth.AllowRegister = input.Public.Auth.AllowRegister
	settings.Public.Auth.Legal = input.Public.Auth.Legal
	settings = normalizeSettings(settings)
	keepPrivateAuthSecrets(&settings, saved)
	result, err := repository.SaveSettings(settings, now())
	if err == nil {
		RefreshAILogCleanupScheduler()
	}
	return hidePrivateAPIKeys(result), err
}

// SaveAdminStorageSettings 只更新存储设置。
func SaveAdminStorageSettings(input model.Settings) (model.Settings, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	saved = normalizeSettings(saved)
	settings := saved
	incoming := normalizePrivateStorageSetting(input.Private.Storage)
	incoming.AllowUserGlobalProvider = false
	incoming.Providers = hardCutPrivateStorageProviders(incoming.Providers)
	incoming.Mode = storageEffectiveMode(incoming)
	if err := validateEnabledStorageProviderTypes(incoming.Providers); err != nil {
		return model.Settings{}, err
	}
	if err := validateAdminStorageSettings(incoming); err != nil {
		return model.Settings{}, err
	}
	settings.Private.Storage = incoming
	settings = normalizeSettings(settings)
	keepPrivateStorageSecrets(&settings, saved)
	keepPrivateStorageTestState(&settings, saved)
	result, err := repository.SaveSettings(settings, now())
	if err == nil {
		RefreshStorageCapacityScheduler()
		syncPlatformStorageLocation(result.Private.Storage)
	}
	return hidePrivateAPIKeys(result), err
}

// SaveAdminChannelSettings 只更新模型渠道（写 model_channels）。
func SaveAdminChannelSettings(input model.Settings) (model.Settings, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	saved = normalizeSettings(saved)
	saved, err = AttachSystemChannels(saved)
	if err != nil {
		return model.Settings{}, err
	}
	settings := saved
	settings.Private.Channels = input.Private.Channels
	settings = normalizeSettings(settings)
	for i := range settings.Private.Channels {
		// 库存真相在 channel_models；保存渠道时忽略表单 models，避免覆盖。
		settings.Private.Channels[i].Models = nil
		settings.Private.Channels[i].ModelCapabilities = nil
	}
	keepPrivateAPIKeys(&settings, saved)
	if err := repository.ReplaceModelChannels(settings.Private.Channels); err != nil {
		return model.Settings{}, err
	}
	for _, channel := range settings.Private.Channels {
		if err := refreshChannelModelsCache(channel.ID); err != nil {
			return model.Settings{}, err
		}
	}
	hydrated, err := LoadSystemChannels()
	if err != nil {
		return model.Settings{}, err
	}
	_ = AttachChannelModelInventoryStats(hydrated)
	settings.Private.Channels = hydrated
	settings.Public.ModelChannel.Channels = publicChannelInfos(settings.Private.Channels)
	result, err := repository.SaveSettings(settings, now())
	if err != nil {
		return hidePrivateAPIKeys(result), err
	}
	result.Private.Channels = settings.Private.Channels
	return hidePrivateAPIKeys(result), nil
}

func SaveSettings(settings model.Settings) (model.Settings, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	saved = normalizeSettings(saved)
	saved, err = AttachSystemChannels(saved)
	if err != nil {
		return model.Settings{}, err
	}
	// 公开配置与站点展示由独立的公开配置模块维护，系统设置保存时只更新私有配置。
	settings.Public = saved.Public
	// 渠道只走 SaveAdminChannelSettings / model_channels，通用 SaveSettings 不改渠道。
	settings.Private.Channels = saved.Private.Channels
	settings = normalizeSettings(settings)
	keepPrivateAPIKeys(&settings, saved)
	keepPrivateAuthSecrets(&settings, saved)
	keepPrivateStorageSecrets(&settings, saved)
	if err := validateEnabledStorageProviderTypes(settings.Private.Storage.Providers); err != nil {
		return model.Settings{}, err
	}
	result, err := repository.SaveSettings(settings, now())
	if err == nil {
		RefreshStorageCapacityScheduler()
		RefreshAILogCleanupScheduler()
	}
	result.Private.Channels = settings.Private.Channels
	return hidePrivateAPIKeys(result), err
}

func AdminTestChannelModel(index *int, channel model.ModelChannel, modelName string) (string, error) {
	resolved, err := resolveAdminChannel(index, channel)
	if err != nil {
		return "", err
	}
	return testAdminChannelModel(resolved, modelName)
}

func normalizeSettings(settings model.Settings) model.Settings {
	settings.Private = normalizePrivateSetting(settings.Private)
	settings.Public = normalizePublicSetting(settings.Public)
	return settings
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
	if setting.PluginCenterEnabled == nil {
		enabled := true
		setting.PluginCenterEnabled = &enabled
	}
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
	if setting.PluginCenterEnabled == nil {
		enabled := true
		setting.PluginCenterEnabled = &enabled
	}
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
	setting.AILog = normalizeAILogSetting(setting.AILog)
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
		settings.Private.Storage.Providers[i].SecretAccessKey = ""
	}
	return hidePrivateSmsSecrets(settings)
}

func keepPrivateAPIKeys(settings *model.Settings, saved model.Settings) {
	for i := range settings.Private.Channels {
		current := &settings.Private.Channels[i]
		savedChannel, ok := savedChannelByID(current.ID, saved.Private.Channels)
		if !ok {
			savedChannel, ok = findSavedChannel(*current, saved.Private.Channels, i)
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

func savedChannelByID(id string, saved []model.ModelChannel) (model.ModelChannel, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.ModelChannel{}, false
	}
	for _, item := range saved {
		if item.ID == id {
			return item, true
		}
	}
	return model.ModelChannel{}, false
}

func keepPrivateAuthSecrets(settings *model.Settings, saved model.Settings) {
	keepPrivateSmsSecrets(settings, saved)
}

func findSavedChannel(channel model.ModelChannel, saved []model.ModelChannel, index int) (model.ModelChannel, bool) {
	for _, item := range saved {
		if item.Name == channel.Name && item.BaseURL == channel.BaseURL {
			return item, true
		}
	}
	if index >= 0 && index < len(saved) {
		return saved[index], true
	}
	return model.ModelChannel{}, false
}

func SelectModelChannel(modelName string) (model.ModelChannel, error) {
	return SelectModelChannelForModel(modelName, "", true)
}

func SelectModelChannelForModel(modelName string, channelID string, publicOnly bool) (model.ModelChannel, error) {
	_ = publicOnly
	modelName = strings.TrimSpace(modelName)
	channelID = strings.TrimSpace(channelID)
	if channelID != "" {
		channel, found, err := repository.GetModelChannel(channelID)
		if err != nil {
			return model.ModelChannel{}, err
		}
		if !found || !channel.Enabled {
			return model.ModelChannel{}, errors.New("指定模型渠道不可用")
		}
		if modelName != "" {
			row, ok, err := repository.GetChannelModel(channel.ID, modelName)
			if err != nil {
				return model.ModelChannel{}, err
			}
			if !ok || !row.Enabled {
				return model.ModelChannel{}, errors.New("指定模型渠道不可用")
			}
		}
		return channel, nil
	}
	if modelName == "" {
		return model.ModelChannel{}, errors.New("缺少模型")
	}
	enabled := true
	rows, err := repository.ListChannelModels(repository.ChannelModelListFilter{Enabled: &enabled})
	if err != nil {
		return model.ModelChannel{}, err
	}
	for _, row := range rows {
		if strings.TrimSpace(row.ModelKey) != modelName {
			continue
		}
		channel, found, err := repository.GetModelChannel(row.ChannelID)
		if err != nil {
			return model.ModelChannel{}, err
		}
		if found && channel.Enabled {
			return channel, nil
		}
	}
	return model.ModelChannel{}, errors.New("没有可用供应线路")
}

func HTTPClientForChannel(channel model.ModelChannel) *http.Client {
	timeout := channel.Timeout
	if timeout <= 0 {
		timeout = 600
	}
	return &http.Client{Timeout: time.Duration(timeout) * time.Second}
}

func BuildModelChannelURL(channel model.ModelChannel, path string) string {
	if IsGeminiChannel(channel) {
		return BuildGeminiChannelURL(channel, path)
	}
	return buildOpenAIModelChannelURL(channel, path)
}

func buildOpenAIModelChannelURL(channel model.ModelChannel, path string) string {
	baseURL := normalizeModelChannelBaseURL(channel.BaseURL)
	lowerBaseURL := strings.ToLower(baseURL)
	if !strings.HasSuffix(lowerBaseURL, "/v1") && !strings.HasSuffix(lowerBaseURL, "/api/v3") && !strings.HasSuffix(lowerBaseURL, "/api/plan/v3") && !strings.HasSuffix(lowerBaseURL, "/api/paas/v4") {
		baseURL += "/v1"
	}
	return baseURL + path
}

func normalizeModelChannelBaseURL(baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err == nil && parsed.Scheme != "" && parsed.Host != "" {
		path := strings.TrimRight(parsed.Path, "/")
		lowerPath := strings.ToLower(path)
		for _, versionPath := range []string{"/api/plan/v3", "/api/paas/v4"} {
			if index := strings.Index(lowerPath, versionPath); index >= 0 {
				end := index + len(versionPath)
				if len(lowerPath) == end || lowerPath[end] == '/' {
					parsed.Path = path[:end]
					parsed.RawPath = ""
					parsed.RawQuery = ""
					parsed.Fragment = ""
					return strings.TrimRight(parsed.String(), "/")
				}
			}
		}
	}
	return baseURL
}

func uniqueModelNames(models []string) []string {
	result := []string{}
	seen := map[string]bool{}
	for _, item := range models {
		name := strings.TrimSpace(item)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		result = append(result, name)
	}
	return result
}

func repairDefaultModel(current string, models []string, preferred func(string) bool) string {
	current = strings.TrimSpace(current)
	for _, item := range models {
		if item == current {
			return current
		}
	}
	if preferred != nil {
		for _, item := range models {
			if preferred(item) {
				return item
			}
		}
	}
	if len(models) > 0 {
		return models[0]
	}
	return ""
}

func normalizeModelChannel(channel model.ModelChannel) model.ModelChannel {
	channel.APIFormat = normalizeChannelAPIFormat(channel.APIFormat)
	if channel.ID == "" {
		channel.ID = stableModelChannelID(channel)
	}
	if channel.Models == nil {
		channel.Models = []string{}
	}
	if channel.Timeout <= 0 {
		channel.Timeout = 600
	}
	return channel
}

func resolveAdminChannel(index *int, channel model.ModelChannel) (model.ModelChannel, error) {
	resolved := normalizeModelChannel(channel)
	if strings.TrimSpace(resolved.APIKey) == "" {
		saved, err := LoadSystemChannels()
		if err != nil {
			return model.ModelChannel{}, err
		}
		if index != nil && *index >= 0 && *index < len(saved) {
			if resolved.APIKey == "" {
				resolved.APIKey = saved[*index].APIKey
			}
			if resolved.BaseURL == "" {
				resolved.BaseURL = saved[*index].BaseURL
			}
			if resolved.Name == "" {
				resolved.Name = saved[*index].Name
			}
		}
		if resolved.APIKey == "" {
			if savedChannel, ok := findSavedChannel(resolved, saved, -1); ok {
				resolved.APIKey = savedChannel.APIKey
			}
		}
	}
	if strings.TrimSpace(resolved.BaseURL) == "" {
		return model.ModelChannel{}, safeMessageError{message: "缺少接口地址"}
	}
	if strings.TrimSpace(resolved.APIKey) == "" {
		return model.ModelChannel{}, safeMessageError{message: "缺少 API Key"}
	}
	return resolved, nil
}

func testAdminChannelModel(channel model.ModelChannel, modelName string) (string, error) {
	if strings.TrimSpace(modelName) == "" {
		return "", errors.New("缺少模型名称")
	}
	if strings.TrimSpace(channel.BaseURL) == "" {
		return "", safeMessageError{message: "缺少接口地址"}
	}
	if strings.TrimSpace(channel.APIKey) == "" {
		return "", safeMessageError{message: "缺少 API Key"}
	}
	proto, _ := channelModelProtocolBinding(channel, modelName)
	if strings.TrimSpace(proto) == "" {
		return "渠道配置格式已通过。该模型尚未绑定请求协议，请在「请求协议」页绑定后再验证真实生成。", nil
	}
	return "渠道配置格式已通过。已绑定请求协议 " + proto + "；请在对应创作入口验证实际生成。", nil
}

func readAdminChannelError(body []byte, statusCode int, fallback string) error {
	var payload struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg string `json:"msg"`
	}
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil {
		if payload.Error != nil && strings.TrimSpace(payload.Error.Message) != "" {
			return safeMessageError{message: payload.Error.Message}
		}
		if strings.TrimSpace(payload.Msg) != "" {
			return safeMessageError{message: payload.Msg}
		}
	}
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return safeMessageError{message: fmt.Sprintf("上游接口鉴权失败（%d），请检查 API Key、套餐权限或模型权限", statusCode)}
	}
	if statusCode == http.StatusTooManyRequests {
		return safeMessageError{message: "上游接口限流或额度不足（429），请稍后重试或检查额度"}
	}
	if statusCode > 0 {
		return safeMessageError{message: fmt.Sprintf("%s：%d", fallback, statusCode)}
	}
	return safeMessageError{message: fallback}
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

func keepPrivateStorageSecrets(settings *model.Settings, saved model.Settings) {
	for i := range settings.Private.Storage.Providers {
		current := &settings.Private.Storage.Providers[i]
		if strings.TrimSpace(current.SecretAccessKey) != "" && strings.TrimSpace(current.SessionToken) != "" {
			continue
		}
		if provider, ok := findSavedStorageProvider(*current, saved.Private.Storage.Providers, i); ok {
			if strings.TrimSpace(current.SecretAccessKey) == "" {
				current.SecretAccessKey = provider.SecretAccessKey
			}
			if strings.TrimSpace(current.SessionToken) == "" {
				current.SessionToken = provider.SessionToken
			}
		}
	}
}

func findSavedStorageProvider(provider model.StorageProvider, saved []model.StorageProvider, index int) (model.StorageProvider, bool) {
	for _, item := range saved {
		if provider.ID != "" && item.ID == provider.ID {
			return item, true
		}
		if item.Type == provider.Type && item.Name == provider.Name && item.Endpoint == provider.Endpoint && item.Bucket == provider.Bucket {
			return item, true
		}
	}
	if index >= 0 && index < len(saved) && saved[index].Type == provider.Type {
		return saved[index], true
	}
	return model.StorageProvider{}, false
}

func validateEnabledStorageProviderTypes(providers []model.StorageProvider) error {
	enabled := 0
	for _, provider := range providers {
		if provider.Type != model.StorageProviderTypeS3 {
			return safeMessageError{message: "仅支持 S3 兼容对象存储"}
		}
		if provider.Enabled {
			enabled++
		}
	}
	if enabled > 1 {
		return safeMessageError{message: "只能启用一个对象存储配置"}
	}
	return nil
}

func hardCutPrivateStorageProviders(providers []model.StorageProvider) []model.StorageProvider {
	result := make([]model.StorageProvider, 0, 1)
	for _, provider := range providers {
		if provider.Type != model.StorageProviderTypeS3 {
			continue
		}
		if !provider.Enabled {
			continue
		}
		normalized := normalizeStorageProvider(provider)
		if normalized.ID == "" {
			normalized.ID = uuid.NewString()
		}
		result = append(result, normalized)
	}
	return result
}

func storageEffectiveMode(storage model.PrivateStorageSetting) string {
	if HasAdminStorageProvider(storage) {
		return "server_sqlite_s3"
	}
	if validateServerPublicBaseURL(storage.ServerPublicBaseURL) == nil {
		return "server_local"
	}
	return "local_indexeddb"
}

func keepPrivateStorageTestState(next *model.Settings, saved model.Settings) {
	for i := range next.Private.Storage.Providers {
		current := next.Private.Storage.Providers[i]
		if storageProviderTestMatches(current) {
			continue
		}
		if matched, ok := findSavedStorageProvider(current, saved.Private.Storage.Providers, i); ok && storageProviderTestMatches(matched) && storageConnectionLocationDigest(matched) == storageConnectionLocationDigest(current) {
			current.TestedAt = matched.TestedAt
			current.TestedDigest = matched.TestedDigest
			next.Private.Storage.Providers[i] = current
		}
	}
}

func normalizePrivateStorageSetting(setting model.PrivateStorageSetting) model.PrivateStorageSetting {
	if setting.Mode == "" {
		setting.Mode = "local_indexeddb"
		setting.AllowUserGlobalProvider = true
	}
	if setting.CapacityLimitBytes <= 0 {
		setting.CapacityLimitBytes = 9 * 1024 * 1024 * 1024
	}
	if setting.LocalOffloadBudgetBytes <= 0 {
		setting.LocalOffloadBudgetBytes = 10 << 30
	}
	if setting.OffloadEnabled == nil {
		enabled := true
		setting.OffloadEnabled = &enabled
	}
	setting.CapacityCheck = normalizeStorageCapacityCheckSetting(setting.CapacityCheck)
	setting.ServerPublicBaseURL = strings.TrimRight(strings.TrimSpace(setting.ServerPublicBaseURL), "/")
	if setting.Providers == nil {
		setting.Providers = []model.StorageProvider{}
	}
	for i := range setting.Providers {
		setting.Providers[i] = normalizeStorageProvider(setting.Providers[i])
	}
	setting.Mode = storageEffectiveMode(setting)
	return setting
}

func normalizeStorageCapacityCheckSetting(setting model.StorageCapacityCheckSetting) model.StorageCapacityCheckSetting {
	if setting.Cron == "" {
		setting.Cron = "0 */6 * * *"
	}
	if setting.Enabled == nil {
		enabled := false
		setting.Enabled = &enabled
	}
	return setting
}

func normalizeStorageProvider(provider model.StorageProvider) model.StorageProvider {
	provider.Name = strings.TrimSpace(provider.Name)
	provider.Vendor = strings.ToLower(strings.TrimSpace(provider.Vendor))
	provider.Type = strings.ToLower(strings.TrimSpace(provider.Type))
	if provider.Type == "" {
		provider.Type = model.StorageProviderTypeS3
	}
	provider.Endpoint = strings.TrimRight(strings.TrimSpace(provider.Endpoint), "/")
	provider.Bucket = strings.TrimSpace(provider.Bucket)
	provider.AccessKeyID = strings.TrimSpace(provider.AccessKeyID)
	provider.PathPrefix = strings.Trim(strings.TrimSpace(provider.PathPrefix), "/")
	if provider.PathPrefix == "" {
		provider.PathPrefix = "canvas"
	}
	provider.SessionToken = strings.TrimSpace(provider.SessionToken)
	provider.S3Preset = strings.ToLower(strings.TrimSpace(provider.S3Preset))
	if provider.S3Preset == "" {
		provider.S3Preset = "custom"
	}
	if provider.Type == model.StorageProviderTypeS3 && provider.Region == "" && provider.Vendor != model.StorageVendorVolcengine && provider.Vendor != model.StorageVendorTencent {
		provider.Region = "auto"
	}
	if provider.Type == model.StorageProviderTypeS3 {
		provider = applyVendorLocation(provider)
	}
	if provider.ID == "" {
		provider.ID = stableStorageProviderID(provider)
	}
	return provider
}

func stableStorageProviderID(provider model.StorageProvider) string {
	return "storage-" + providerSecureHash([]string{provider.OwnerUserID, provider.Type, provider.Name, provider.Endpoint, provider.Bucket, provider.PathPrefix})
}

func stableModelChannelID(channel model.ModelChannel) string {
	return "channel-" + providerSecureHash([]string{channel.Name, channel.BaseURL})
}

func providerSecureHash(parts []string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:16]
}

func publicChannelInfos(channels []model.ModelChannel) []model.PublicModelChannelInfo {
	result := []model.PublicModelChannelInfo{}
	for _, channel := range channels {
		if !channel.Enabled || channel.BaseURL == "" || len(channel.Models) == 0 {
			continue
		}
		models := append([]string{}, channel.Models...)
		modelCapabilities := map[string]string{}
		for _, name := range models {
			if capability, ok := channel.ModelCapabilities[name]; ok {
				modelCapabilities[name] = capability
			}
		}
		result = append(result, model.PublicModelChannelInfo{
			ID:                channel.ID,
			APIFormat:         channel.APIFormat,
			Name:              channel.Name,
			BaseURL:           channel.BaseURL,
			Models:            models,
			Timeout:           channel.Timeout,
			Enabled:           channel.Enabled,
			Remark:            channel.Remark,
			ModelCapabilities: modelCapabilities,
		})
	}
	return result
}
