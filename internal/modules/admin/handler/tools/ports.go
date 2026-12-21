package tools

import (
	context "context"
	adminsvc "mfncanvas/internal/modules/admin/service"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext func(ctx context.Context) (AuthUser, bool)
	ToolsUseCases   ToolsUseCases
}

type ToolsUseCases struct {
	ListCanvasTools       func(userID string, req adminsvc.ToolListRequest) (*adminsvc.ToolList, error)
	CanvasToolDetail      func(userID string, toolID int64) (*adminsvc.ToolItem, error)
	SetCanvasToolFavorite func(userID string, toolID int64, favorite bool) (*adminsvc.ToolItem, error)
}
