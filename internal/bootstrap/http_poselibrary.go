package bootstrap

import (
	"context"
	"log/slog"

	"gorm.io/gorm"

	poselibraryapp "mfncanvas/internal/modules/poselibrary/application"
	poselibraryhandler "mfncanvas/internal/modules/poselibrary/handler"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/audit"
)

func bindPoseLibraryHTTP(store *gorm.DB, svc *poselibraryapp.Service, logger *slog.Logger) poselibraryhandler.Endpoints {
	return poselibraryhandler.Endpoints{
		UseCases: poselibraryhandler.UseCases{
			CurrentActor: func(ctx context.Context) (string, bool, bool) {
				user, ok := userssvc.UserFromContext(ctx)
				if !ok {
					return "", false, false
				}
				return user.ID, user.Role == "admin", true
			},
			RecordAudit: func(ctx context.Context, action, targetType, targetID, summary string, metadata map[string]any) {
				actor, _ := userssvc.UserFromContext(ctx)
				if err := audit.AppendAdminAudit(store, actor.ID, action, targetType, targetID, summary, metadata); err != nil && logger != nil {
					logger.Warn("record pose library admin audit failed", "action", action, "target_id", targetID, "err", err)
				}
			},
			Catalog:              svc.Catalog,
			ReadItemFileWithETag: svc.ReadItemFileWithETag,
			CopyToUserResources:  svc.CopyToUserResources,
			AdminList:            svc.AdminList,
			CreateCustomItem:     svc.CreateCustomItem,
			UpdateItem:           svc.UpdateItem,
			DeleteItem:           svc.DeleteItem,
			Bulk:                 svc.Bulk,
			PreviewImport:        svc.PreviewImport,
			Import:               svc.Import,
			SyncImages:           svc.SyncImages,
		},
	}
}
