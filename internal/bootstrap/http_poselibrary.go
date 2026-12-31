package bootstrap

import (
	"context"

	poselibraryapp "mfncanvas/internal/modules/poselibrary/application"
	poselibraryhandler "mfncanvas/internal/modules/poselibrary/handler"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/shared/userprincipal"
)

func bindPoseLibraryHTTP(svc *poselibraryapp.Service) poselibraryhandler.Endpoints {
	return poselibraryhandler.Endpoints{
		UseCases: poselibraryhandler.UseCases{
			CurrentActor: func(ctx context.Context) (userprincipal.Actor, bool) {
				user, ok := userssvc.UserFromContext(ctx)
				if !ok {
					return userprincipal.Actor{}, false
				}
				return user.Actor(), true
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
