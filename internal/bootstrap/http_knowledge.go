package bootstrap

import (
	"context"

	knowledgeapp "mfncanvas/internal/modules/knowledge/application"
	knowledgehandler "mfncanvas/internal/modules/knowledge/handler"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/shared/userprincipal"
)

func bindKnowledgeHTTP(svc *knowledgeapp.Service) knowledgehandler.Endpoints {
	return knowledgehandler.Endpoints{
		UseCases: knowledgehandler.UseCases{
			CurrentActor: func(ctx context.Context) (userprincipal.Actor, bool) {
				user, ok := userssvc.UserFromContext(ctx)
				if !ok {
					return userprincipal.Actor{}, false
				}
				return user.Actor(), true
			},
			ListUserSources:        svc.ListUserSources,
			CreateUserSource:       svc.CreateUserSource,
			UpdateUserSource:       svc.UpdateUserSource,
			DeleteUserSource:       svc.DeleteUserSource,
			ListUserSourceEntries:  svc.ListUserSourceEntries,
			CreateUserEntries:      svc.CreateUserEntries,
			UpdateUserEntry:        svc.UpdateUserEntry,
			DeleteUserEntry:        svc.DeleteUserEntry,
			ListActiveStylePresets: svc.ListActiveStylePresets,
			GetAdminStats:          svc.GetAdminStats,
			SetSystemSourceEnabled: svc.SetSystemSourceEnabled,
			ResyncBuiltinBundle:    svc.ResyncBuiltin,
			QueryAdminEntries:      svc.QueryAdminEntries,
			CreateAdminEntry:       svc.CreateAdminEntry,
			UpdateAdminEntry:       svc.UpdateAdminEntry,
			DeleteAdminEntry:       svc.DeleteAdminEntry,
			ReviewSystemEntry:      svc.ReviewSystemEntry,
			BrowseAdminCategories:  svc.BrowseAdminCategories,
			ImportAdminEntries:     svc.ImportAdminEntries,
		},
	}
}
