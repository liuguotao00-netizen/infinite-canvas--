package application

import (
	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// Actor 是设置应用层的最小操作者投影，避免 settings 依赖 users/model。
type Actor = userprincipal.Actor

// ChannelSettingsPort 是 settings 聚合与 channels 模块之间的窄端口。
// settings 不直接读写 model_channels；实现由 channels 模块提供并在 bootstrap 注入。
type ChannelSettingsPort interface {
	// NormalizeChannels 归一化渠道配置（APIFormat、ID、超时、退役模型等）。
	NormalizeChannels(channels []settingsdto.ChannelConfig) []settingsdto.ChannelConfig
	// ListChannels 读取全部系统渠道（含停用，不含软删）。
	ListChannels(tx *gorm.DB) ([]settingsdto.ChannelConfig, error)
	// HydrateChannels 按 channel_models 启用行回填 Models 与 ModelCapabilities。
	HydrateChannels(tx *gorm.DB, channels []settingsdto.ChannelConfig) ([]settingsdto.ChannelConfig, error)
	// AttachInventoryStats 附加库存统计（InventoryModelCount/EnabledModelCount）。
	AttachInventoryStats(tx *gorm.DB, channels []settingsdto.ChannelConfig) error
	// SaveChannels 以硬切语义替换系统渠道（model_channels + 媒体传输 + 缓存刷新）。
	SaveChannels(tx *gorm.DB, channels []settingsdto.ChannelConfig) error
}

// Deps 是 settings 应用服务通过 bootstrap 注入的跨域能力。
type Deps struct {
	Channels ChannelSettingsPort
	// NormalizePayment 归一化支付/销售配置（由 payment 域提供 USD/CNY 汇率格式化）。
	NormalizePayment func(settingsdto.PrivatePaymentSetting) settingsdto.PrivatePaymentSetting
	// RefreshLogCleanup 在日志清理配置保存后刷新模块定时任务。
	RefreshLogCleanup func()
}

// Service 承载设置聚合的读写、校验、脱敏与功能开关用例。
type Service struct {
	store *gorm.DB
	deps  Deps
}

func New(db *gorm.DB, deps Deps) Service {
	return Service{store: db, deps: deps}
}
