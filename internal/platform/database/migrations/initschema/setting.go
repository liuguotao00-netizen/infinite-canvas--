package initschema

import "encoding/json"

type SettingKey string

const (
	SettingKeyPublic                               SettingKey = "public"
	SettingKeyPrivate                              SettingKey = "private"
	SettingKeyCreditPolicy                         SettingKey = "credit_policy"
	SettingKeyBillingAutoRefund                    SettingKey = "billing_auto_refund"
	SettingKeyFeatureAvailability                  SettingKey = "feature_availability"
	SettingKeyAgentSkillsInitialized               SettingKey = "agent-skills-initialized"
	SettingKeyCreativeWorkflowsOfficialInitialized SettingKey = "creative-workflows-official-initialized"
)

type WorkflowFieldMapping struct {
	ID              string `json:"id,omitempty"`
	NodeID          string `json:"nodeId"`
	ClassType       string `json:"classType,omitempty"`
	FieldName       string `json:"fieldName"`
	FieldType       string `json:"fieldType,omitempty"`
	Label           string `json:"label,omitempty"`
	Role            string `json:"role,omitempty"`
	SafeToOverride  *bool  `json:"safeToOverride,omitempty"`
	OptionsSource   string `json:"optionsSource,omitempty"`
	Source          string `json:"source,omitempty"`
	SourceIndex     int    `json:"sourceIndex,omitempty"`
	ImageOrder      int    `json:"imageOrder,omitempty"`
	FieldValue      any    `json:"fieldValue,omitempty"`
	Value           any    `json:"value,omitempty"`
	Default         any    `json:"default,omitempty"`
	DefaultValue    any    `json:"defaultValue,omitempty"`
	Enabled         *bool  `json:"enabled,omitempty"`
	Required        bool   `json:"required,omitempty"`
	RandomEnabled   bool   `json:"randomEnabled,omitempty"`
	SourceAutomatic *bool  `json:"sourceAutomatic,omitempty"`
	Options         []any  `json:"options,omitempty"`
	Min             any    `json:"min,omitempty"`
	Max             any    `json:"max,omitempty"`
	Step            any    `json:"step,omitempty"`
}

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
}

// PublicSetting 公开配置。公开存储配置唯一来源为 /api/storage/config，不再在公开设置中投影 storage。
type PublicSetting struct {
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

// PrivateSetting 私有配置。
// Channels 仅 API/内存装配字段；落库时由 repository 剥离，真相源是 model_channels 表。
type PrivateSetting struct {
	Channels []ModelChannel        `json:"channels"`
	APILog   APILogSetting         `json:"apiLog"`
	Auth     PrivateAuthSetting    `json:"auth"`
	Runtime  RuntimePolicySetting  `json:"runtime"`
	Payment  PrivatePaymentSetting `json:"payment"`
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

// SmsAuthSetting 短信登录配置，各厂商保存凭据、签名与模板，运行时仅使用 Provider 指定的一家。
type SmsAuthSetting struct {
	Provider            string           `json:"provider"`
	CodeTTLSeconds      int              `json:"codeTtlSeconds"`
	SendIntervalSeconds int              `json:"sendIntervalSeconds"`
	PhoneHourlyLimit    int              `json:"phoneHourlyLimit"`
	PhoneDailyLimit     int              `json:"phoneDailyLimit"`
	IPHourlyLimit       int              `json:"ipHourlyLimit"`
	IPDailyLimit        int              `json:"ipDailyLimit"`
	GlobalDailyLimit    int              `json:"globalDailyLimit"`
	PhoneBlacklist      []string         `json:"phoneBlacklist"`
	IPBlacklist         []string         `json:"ipBlacklist"`
	Aliyun              SmsVendorSetting `json:"aliyun"`
	Tencent             SmsVendorSetting `json:"tencent"`
}

// SmsVendorSetting 单个短信厂商配置。
type SmsVendorSetting struct {
	AccessKeyID     string             `json:"accessKeyId"`
	AccessKeySecret string             `json:"accessKeySecret"`
	Region          string             `json:"region"`
	SDKAppID        string             `json:"sdkAppId"`
	SignName        string             `json:"signName"`
	Templates       SmsTemplateSetting `json:"templates"`
}

// SmsTemplateSetting 各场景模板 ID。
type SmsTemplateSetting struct {
	Login         string `json:"login"`
	Register      string `json:"register"`
	ResetPassword string `json:"resetPassword"`
	Bind          string `json:"bind"`
}

// Setting 系统配置。
type Setting struct {
	Key       SettingKey      `json:"key" gorm:"primaryKey"`
	Value     json.RawMessage `json:"value" gorm:"serializer:json"`
	CreatedAt string          `json:"createdAt" gorm:"size:64"`
	UpdatedAt string          `json:"updatedAt" gorm:"size:64"`
}

// Settings 系统公开和私有配置。
type Settings struct {
	Public  PublicSetting  `json:"public"`
	Private PrivateSetting `json:"private"`
}
