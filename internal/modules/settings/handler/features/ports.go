package settings

import (
	context "context"
	settingssvc "mfncanvas/internal/modules/settings/service"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext             func(ctx context.Context) (AuthUser, bool)
	FeatureAvailabilityUseCases FeatureAvailabilityUseCases
}

type FeatureAvailabilityUseCases struct {
	AdminFeatureAvailability  func(actor AuthUser) (settingssvc.FeatureAvailability, error)
	UpdateFeatureAvailability func(actor AuthUser, value settingssvc.FeatureAvailability) (settingssvc.FeatureAvailability, error)
}
