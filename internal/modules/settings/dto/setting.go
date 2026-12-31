package dto

type SettingKey string

const (
	SettingKeyPublic                               SettingKey = "public"
	SettingKeyPrivate                              SettingKey = "private"
	SettingKeyCreditPolicy                         SettingKey = "credit_policy"
	SettingKeyBillingAutoRefund                    SettingKey = "billing_auto_refund"
	SettingKeyFeatureAvailability                  SettingKey = "feature_availability"
	SettingKeyAgentToolPolicy                      SettingKey = "agent_tool_policy"
	SettingKeyAgentSkillsInitialized               SettingKey = "agent-skills-initialized"
	SettingKeyCreativeWorkflowsOfficialInitialized SettingKey = "creative-workflows-official-initialized"
	SettingKeyModelGroupOrder                      SettingKey = "model_group_order_v1"
)

type WorkflowEntry struct {
	Provider      string                 `json:"provider"`
	Kind          string                 `json:"kind"`
	WorkflowID    string                 `json:"workflowId"`
	Title         string                 `json:"title"`
	Capability    string                 `json:"capability"`
	Enabled       bool                   `json:"enabled"`
	Fields        []WorkflowFieldMapping `json:"fields"`
	WorkflowJSON  map[string]any         `json:"workflowJson,omitempty"`
	WorkflowGraph map[string]any         `json:"workflowGraph,omitempty"`
}

// PublicModelChannelSetting 公开模型渠道配置。创作模型以 channel_models 为准。
type PublicModelChannelSetting struct {
	Channels      []PublicModelChannelInfo `json:"channels"`
	SystemPrompt  string                   `json:"systemPrompt"`
	SystemPrompts SystemPromptSetting      `json:"systemPrompts"`
}

type SystemPromptSetting struct {
	Image         string `json:"image"`
	Video         string `json:"video"`
	Text          string `json:"text"`
	Workflow      string `json:"workflow"`
	WorkflowAgent string `json:"workflowAgent"`
}

type PublicModelChannelInfo struct {
	ID        string   `json:"id"`
	APIFormat string   `json:"apiFormat,omitempty"`
	Name      string   `json:"name"`
	BaseURL   string   `json:"baseUrl"`
	Models    []string `json:"models"`
	Timeout   int      `json:"timeout"`
	Enabled   bool     `json:"enabled"`
	Remark    string   `json:"remark"`
}

// PublicFeatureAvailability 站点功能开关的公开投影。真相在 settings key=feature_availability，不写入 public 配置行。
type PublicFeatureAvailability struct {
	CreditsEnabled              bool `json:"creditsEnabled"`
	FrontendModelsEnabled       bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled         bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers bool `json:"systemPluginsVisibleToUsers"`
	LocalBridgeEnabled          bool `json:"localBridgeEnabled"`
}

// PublicGenerationPolicy 生成前置策略的只读公开投影，供前端按服务端配置对齐参考图上传阈值，不写入 public 配置行。
type PublicGenerationPolicy struct {
	ImageCompressEnabled bool `json:"imageCompressEnabled"`
}

// PublicSetting 前台公开配置（5 键：modelChannel / auth / site / features / generationPolicy）。
// 公开存储配置唯一来源为 /api/storage/config，不再在公开设置中投影 storage。
type PublicSetting struct {
	ModelChannel     PublicModelChannelSetting `json:"modelChannel"`
	Auth             PublicAuthSetting         `json:"auth"`
	Site             PublicSiteSetting         `json:"site"`
	Features         PublicFeatureAvailability `json:"features"`
	GenerationPolicy PublicGenerationPolicy    `json:"generationPolicy"`
}

// AdminPublicSettingsPayload 管理端公开配置子域（GET/POST /api/admin/settings/public）纯粹 4 键对称 DTO，
// 不含前台只读派生投影 generationPolicy。
type AdminPublicSettingsPayload struct {
	ModelChannel PublicModelChannelSetting `json:"modelChannel"`
	Auth         PublicAuthSetting         `json:"auth"`
	Site         PublicSiteSetting         `json:"site"`
	Features     PublicFeatureAvailability `json:"features"`
}

// PublicSiteSetting 站点展示配置（首页走马灯）。常驻通知已独立为 banner_announcements 表。
type PublicSiteSetting struct {
	HomeBanners []SiteHomeBanner `json:"homeBanners"`
}

// SiteHomeBanner 首页走马灯条目。
type SiteHomeBanner struct {
	ImageURL string `json:"imageUrl"`
	VideoURL string `json:"videoUrl"`
	LinkURL  string `json:"linkUrl"`
	Alt      string `json:"alt"`
	Enabled  bool   `json:"enabled"`
}

type PublicAuthSetting struct {
	AllowRegister *bool                `json:"allowRegister"`
	Sms           PublicSmsAuthSetting `json:"sms"`
	Legal         PublicLegalSetting   `json:"legal"`
}

type PublicSmsAuthSetting struct {
	Enabled bool `json:"enabled"`
}

// PublicLegalSetting 注册协议与隐私政策链接，后台可配置。
type PublicLegalSetting struct {
	TermsURL   string `json:"termsUrl"`
	PrivacyURL string `json:"privacyUrl"`
}

// PrivateSetting 私有配置。渠道模型真相源在 model_channels 表，不存储在 settings JSON。
type PrivateSetting struct {
	APILog  APILogSetting         `json:"apiLog"`
	Auth    PrivateAuthSetting    `json:"auth"`
	Runtime RuntimePolicySetting  `json:"runtime"`
	Payment PrivatePaymentSetting `json:"payment"`
}

// PrivatePaymentSetting 销售开关与充值结算汇率；渠道密钥走 PaymentProviderConfig。
type PrivatePaymentSetting struct {
	DefaultCurrency string                 `json:"defaultCurrency"` // 商品默认币种，空则 CNY
	UsdCnyRate      string                 `json:"usdCnyRate"`      // 1 USD = N CNY，如 7.25
	Membership      MembershipSalesSetting `json:"membership"`
	Storage         StorageSalesSetting    `json:"storage"`
}

type APILogSetting struct {
	Cleanup APICallLogCleanupSetting `json:"cleanup"`
}

type APICallLogCleanupSetting struct {
	Enabled       *bool  `json:"enabled"`
	RetentionDays int    `json:"retentionDays"`
	Cron          string `json:"cron"`
}

type PrivateAuthSetting struct {
	Sms SmsAuthSetting `json:"sms"`
}

// Settings 系统公开和私有配置。
type Settings struct {
	Public  PublicSetting  `json:"public"`
	Private PrivateSetting `json:"private"`
}

// AdminBasicAuthSetting 管理端基础设置中的认证子项（不含只读 sms.enabled，短信开关归口 /api/admin/settings/sms）。
type AdminBasicAuthSetting struct {
	AllowRegister *bool              `json:"allowRegister"`
	Legal         PublicLegalSetting `json:"legal"`
}

// AdminBasicSettingsPayload 管理端基础设置（GET/POST /api/admin/settings/basic）最小子域 DTO。
type AdminBasicSettingsPayload struct {
	Auth   AdminBasicAuthSetting `json:"auth"`
	APILog APILogSetting         `json:"apiLog"`
}

// AdminSmsSettingsPayload 管理端短信登录设置（GET/POST /api/admin/settings/sms）最小子域 DTO。
type AdminSmsSettingsPayload struct {
	Enabled bool           `json:"enabled"`
	Sms     SmsAuthSetting `json:"sms"`
}
