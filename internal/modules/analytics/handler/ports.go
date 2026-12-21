package analytics

import (
	context "context"
	analytics "mfncanvas/internal/modules/analytics"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	Analytics       analytics.Service
	UserFromContext func(ctx context.Context) (AuthUser, bool)
}
