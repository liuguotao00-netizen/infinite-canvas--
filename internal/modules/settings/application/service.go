package application

import (
	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// Actor 是设置应用层的最小操作者投影，避免 settings 依赖 users/model。
type Actor = userprincipal.Actor

// Deps 是 settings 应用服务通过 bootstrap 注入的跨域能力。
type Deps struct {
	// NormalizePayment 归一化支付/销售配置（由 payment 域提供 USD/CNY 汇率格式化）。
	NormalizePayment func(settingsdto.PrivatePaymentSetting) settingsdto.PrivatePaymentSetting
	// RefreshLogCleanup 在日志清理配置保存后刷新模块定时任务。
	RefreshLogCleanup func()
	// OnChannelsSaved 在系统渠道保存事务提交后失效渠道路由缓存（由 bootstrap 注入 channels 的 Catalog.Invalidate）。
	OnChannelsSaved func()
	// PublicGenerationPolicy 读取生成域的公开策略只读投影（如是否开启服务端大图自动压缩）。
	PublicGenerationPolicy func() settingsdto.PublicGenerationPolicy
}

// Service 承载设置聚合的读写、校验、脱敏与功能开关用例。
type Service struct {
	store *gorm.DB
	deps  Deps
}

func New(db *gorm.DB, deps Deps) Service {
	return Service{store: db, deps: deps}
}
