package model

import "encoding/json"

type SettingKey string

const (
	SettingKeyPublic                               SettingKey = "public"
	SettingKeyPrivate                              SettingKey = "private"
	SettingKeyCreditPolicy                         SettingKey = "credit_policy"
	SettingKeyAgentSkillsInitialized               SettingKey = "agent-skills-initialized"
	SettingKeyCreativeWorkflowsOfficialInitialized SettingKey = "creative-workflows-official-initialized"

	StorageProviderTypeS3    = "s3"
	StorageProviderTypeLocal = "local"

	StorageVendorLocal      = "local"
	StorageVendorVolcengine = "volcengine"
	StorageVendorAliyun     = "aliyun"
	StorageVendorTencent    = "tencent"
	StorageVendorQiniu      = "qiniu"
	StorageVendorS3         = "s3"
)

// ModelChannel 模型渠道配置。
type ModelChannel struct {
	ID           string          `json:"id"`
	Protocol     string          `json:"protocol"`
	Name         string          `json:"name"`
	BaseURL      string          `json:"baseUrl"`
	APIKey       string          `json:"apiKey"`
	Models       []string        `json:"models"`
	Weight       int             `json:"weight"`
	Timeout      int             `json:"timeout"`
	Enabled      bool            `json:"enabled"`
	Remark       string          `json:"remark"`
	UploadAPIKey string          `json:"uploadApiKey,omitempty"`
	BridgeID     string          `json:"bridgeId,omitempty"`
	ComfyURL     string          `json:"comfyUrl,omitempty"`
	WorkflowDir  string          `json:"workflowDir,omitempty"`
	Workflows    []WorkflowEntry `json:"workflows,omitempty"`

	ModelCapabilities    map[string]string `json:"modelCapabilities,omitempty"`
	ParameterTranslation string            `json:"parameterTranslation,omitempty"`
}

type WorkflowFieldMapping struct {
	ID                 string `json:"id,omitempty"`
	NodeID             string `json:"nodeId"`
	ClassType          string `json:"classType,omitempty"`
	FieldName          string `json:"fieldName"`
	FieldType          string `json:"fieldType,omitempty"`
	Label              string `json:"label,omitempty"`
	Role               string `json:"role,omitempty"`
	SafeToOverride     *bool  `json:"safeToOverride,omitempty"`
	OptionsSource      string `json:"optionsSource,omitempty"`
	Source             string `json:"source,omitempty"`
	SourceIndex        int    `json:"sourceIndex,omitempty"`
	ImageOrder         int    `json:"imageOrder,omitempty"`
	FieldValue         any    `json:"fieldValue,omitempty"`
	Value              any    `json:"value,omitempty"`
	Default            any    `json:"default,omitempty"`
	DefaultValue       any    `json:"defaultValue,omitempty"`
	Enabled            *bool  `json:"enabled,omitempty"`
	Required           bool   `json:"required,omitempty"`
	RandomEnabled      bool   `json:"randomEnabled,omitempty"`
	BindPrompt         bool   `json:"bindPrompt,omitempty"`
	SourceFromUpstream bool   `json:"sourceFromUpstream,omitempty"`
	SourceAutomatic    *bool  `json:"sourceAutomatic,omitempty"`
	Options            []any  `json:"options,omitempty"`
	Min                any    `json:"min,omitempty"`
	Max                any    `json:"max,omitempty"`
	Step               any    `json:"step,omitempty"`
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

type WorkflowSummary struct {
	Provider   string `json:"provider"`
	Kind       string `json:"kind"`
	WorkflowID string `json:"workflowId"`
	Title      string `json:"title"`
	Capability string `json:"capability"`
	Enabled    bool   `json:"enabled"`
}

// ModelCost 仅用于启动时从旧 public.modelCosts JSON 迁入 logical_models；写入一律清空。
type ModelCost struct {
	Model      string  `json:"model"`
	Resolution string  `json:"resolution,omitempty"`
	Credits    float64 `json:"credits"`
}

// PublicModelChannelSetting 公开模型渠道配置。
type PublicModelChannelSetting struct {
	AvailableModels        []string                 `json:"availableModels"`
	AvailableWorkflows     []string                 `json:"availableWorkflows"`
	ModelCosts             []ModelCost              `json:"modelCosts,omitempty"` // deprecated: migrate-only
	Channels               []PublicModelChannelInfo `json:"channels"`
	DefaultModel           string                   `json:"defaultModel"`
	DefaultImageModel      string                   `json:"defaultImageModel"`
	DefaultVideoModel      string                   `json:"defaultVideoModel"`
	DefaultTextModel       string                   `json:"defaultTextModel"`
	DefaultAudioModel      string                   `json:"defaultAudioModel"`
	StreamImages             bool                `json:"streamImages"`
	ResponseFormatB64Json    bool                `json:"responseFormatB64Json"`
	CodexCli                 bool                `json:"codexCli"`
	VideoGenerateAudio       bool                `json:"videoGenerateAudio"`
	CanvasImageCount         string              `json:"canvasImageCount"`
	NodeRegenerateBehavior   string              `json:"nodeRegenerateBehavior"`
	SystemPrompt             string              `json:"systemPrompt"`
	SystemPrompts            SystemPromptSetting `json:"systemPrompts"`
}

type SystemPromptSetting struct {
	Image         string `json:"image"`
	Video         string `json:"video"`
	Text          string `json:"text"`
	Workflow      string `json:"workflow"`
	WorkflowAgent string `json:"workflowAgent"`
}

type PublicModelChannelInfo struct {
	ParameterTranslationModels []string          `json:"parameterTranslationModels,omitempty"`
	ID                         string            `json:"id"`
	Protocol                   string            `json:"protocol"`
	Name                       string            `json:"name"`
	BaseURL                    string            `json:"baseUrl"`
	Models                     []string          `json:"models"`
	Weight                     int               `json:"weight"`
	Timeout                    int               `json:"timeout"`
	Enabled                    bool              `json:"enabled"`
	Remark                     string            `json:"remark"`
	Workflows                  []WorkflowSummary `json:"workflows,omitempty"`

	ModelCapabilities map[string]string `json:"modelCapabilities,omitempty"`
}

// PublicSetting 公开配置。
type PublicSetting struct {
	ModelChannel PublicModelChannelSetting `json:"modelChannel"`
	Auth         PublicAuthSetting         `json:"auth"`
	Storage      PublicStorageSetting      `json:"storage"`
	Site         PublicSiteSetting         `json:"site"`
}

// PublicSiteSetting 站点展示配置（公告与首页走马灯）。
type PublicSiteSetting struct {
	Announcements []SiteAnnouncement `json:"announcements"`
	HomeBanners   []SiteHomeBanner   `json:"homeBanners"`
}

// SiteAnnouncement 站点公告，Content 支持 [文字](链接) 形式的站内链接。
type SiteAnnouncement struct {
	Content string `json:"content"`
	Enabled bool   `json:"enabled"`
}

// SiteHomeBanner 首页走马灯条目。
type SiteHomeBanner struct {
	ImageURL string `json:"imageUrl"`
	VideoURL string `json:"videoUrl"`
	LinkURL  string `json:"linkUrl"`
	Alt      string `json:"alt"`
	Enabled  bool   `json:"enabled"`
}

type PublicStorageSetting struct {
	Mode                    string `json:"mode"`
	AllowUserGlobalProvider bool   `json:"allowUserGlobalProvider"`
}

type PublicStorageConfig struct {
	PublicStorageSetting
	AutoSyncAllAssets bool `json:"autoSyncAllAssets"`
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
type PrivateSetting struct {
	Channels []ModelChannel        `json:"channels"`
	AILog    AILogSetting          `json:"aiLog"`
	Auth     PrivateAuthSetting    `json:"auth"`
	Storage  PrivateStorageSetting `json:"storage"`
	Runtime  RuntimePolicySetting  `json:"runtime"`
	Payment  PrivatePaymentSetting `json:"payment"`
}

// PrivatePaymentSetting 支付配置。
type PrivatePaymentSetting struct {
	SiteOrigin string                 `json:"siteOrigin"`
	Alipay     AlipayPaymentSetting   `json:"alipay"`
	Membership MembershipSalesSetting `json:"membership"`
	Storage    StorageSalesSetting    `json:"storage"`
}

// AlipayPaymentSetting 支付宝参数。
type AlipayPaymentSetting struct {
	Enabled         bool   `json:"enabled"`
	Sandbox         bool   `json:"sandbox"`
	AppID           string `json:"appId"`
	PrivateKey      string `json:"privateKey"`
	AlipayPublicKey string `json:"alipayPublicKey"`
	ReturnURL       string `json:"returnUrl"`
}

type AILogSetting struct {
	LocalDirectReportEnabled *bool               `json:"localDirectReportEnabled"`
	Cleanup                  AILogCleanupSetting `json:"cleanup"`
}

type AILogCleanupSetting struct {
	Enabled       *bool  `json:"enabled"`
	RetentionDays int    `json:"retentionDays"`
	Cron          string `json:"cron"`
}

type PrivateStorageSetting struct {
	Mode                    string                      `json:"mode"`
	AllowUserGlobalProvider bool                        `json:"allowUserGlobalProvider"`
	ServerPublicBaseURL     string                      `json:"serverPublicBaseUrl"`
	LocalOffloadBudgetBytes int64                       `json:"localOffloadBudgetBytes"`
	OffloadEnabled          *bool                       `json:"offloadEnabled"`
	AutoSyncAllAssets       bool                        `json:"autoSyncAllAssets"`
	Providers               []StorageProvider           `json:"providers"`
	LegacyProviders         []StorageProvider           `json:"legacyProviders,omitempty"`
	CapacityCheck           StorageCapacityCheckSetting `json:"capacityCheck"`
	CapacityLimitBytes      int64                       `json:"capacityLimitBytes"`
}

type StorageProvider struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Vendor              string `json:"vendor,omitempty"` // local 不入 provider；云厂商：volcengine | aliyun | tencent | qiniu | s3
	Type                string `json:"type"`
	Endpoint            string `json:"endpoint"`
	AllowPrivateNetwork bool   `json:"allowPrivateNetwork,omitempty"`
	Region              string `json:"region"`
	Bucket              string `json:"bucket"`
	BucketInHost        bool   `json:"bucketInHost,omitempty"`
	AccessKeyID         string `json:"accessKeyId"`
	SecretAccessKey     string `json:"secretAccessKey"`
	SessionToken        string `json:"sessionToken,omitempty"`
	S3Preset            string `json:"s3Preset,omitempty"`
	PathStyle           bool   `json:"pathStyle,omitempty"`
	PublicBaseURL       string `json:"publicBaseUrl"`
	PathPrefix          string `json:"pathPrefix"`
	Enabled             bool   `json:"enabled"`
	OwnerUserID         string `json:"ownerUserId"`
	CapacityBytes       int64  `json:"capacityBytes"`
	CapacityCheckedAt   string `json:"capacityCheckedAt"`
	CapacityExceeded    bool   `json:"capacityExceeded"`
	TestedAt            string `json:"testedAt,omitempty"`
	TestedDigest        string `json:"testedDigest,omitempty"`
}

type StorageCapacityCheckSetting struct {
	Enabled *bool  `json:"enabled"`
	Cron    string `json:"cron"`
}

type PrivateAuthSetting struct {
	Sms SmsAuthSetting `json:"sms"`
}

// SmsAuthSetting 短信登录配置，各厂商保存凭据、签名与模板，运行时仅使用 Provider 指定的一家。
type SmsAuthSetting struct {
	Provider string `json:"provider"`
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

// TemplateID 返回场景对应的模板 ID。
func (setting SmsTemplateSetting) TemplateID(scene VerificationScene) string {
	switch scene {
	case SceneLogin:
		return setting.Login
	case SceneRegister:
		return setting.Register
	case SceneReset:
		return setting.ResetPassword
	case SceneBind:
		return setting.Bind
	default:
		return ""
	}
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
