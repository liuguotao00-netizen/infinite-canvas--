package bootstrap

import (
	adminsvc "mfncanvas/internal/modules/admin/service"
	userssvc "mfncanvas/internal/modules/users/service"

	gorm "gorm.io/gorm"

	context "context"

	adminhandlertools "mfncanvas/internal/modules/admin/handler/tools"
)

func bindToolsHTTP(store *gorm.DB) adminhandlertools.Endpoints {
	return adminhandlertools.Endpoints{
		UserFromContext: func(ctx context.Context) (adminhandlertools.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		ToolsUseCases: adminhandlertools.ToolsUseCases{
			ListCanvasTools: func(userID string, req adminsvc.ToolListRequest) (*adminsvc.ToolList, error) {
				return adminsvc.ListCanvasTools(store, userID, req)
			},
			CanvasToolDetail: func(userID string, toolID int64) (*adminsvc.ToolItem, error) {
				return adminsvc.CanvasToolDetail(store, userID, toolID)
			},
			SetCanvasToolFavorite: func(userID string, toolID int64, favorite bool) (*adminsvc.ToolItem, error) {
				return adminsvc.SetCanvasToolFavorite(store, userID, toolID, favorite)
			},
		},
	}
}
