package bootstrap

import (
	"context"
	"log/slog"

	"gorm.io/gorm"

	knowledgeapp "mfncanvas/internal/modules/knowledge/application"
	knowledgedto "mfncanvas/internal/modules/knowledge/dto"
	knowledgehandler "mfncanvas/internal/modules/knowledge/handler"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/audit"
)

func bindKnowledgeHTTP(store *gorm.DB, svc *knowledgeapp.Service, logger *slog.Logger) knowledgehandler.Endpoints {
	return knowledgehandler.Endpoints{
		UseCases: knowledgehandler.UseCases{
			CurrentUserID: func(ctx context.Context) (string, bool) {
				user, ok := userssvc.UserFromContext(ctx)
				return user.ID, ok
			},
			RecordAudit: func(ctx context.Context, action, targetType, targetID, summary string, metadata map[string]any) {
				actor, _ := userssvc.UserFromContext(ctx)
				if err := audit.AppendAdminAudit(store, actor.ID, action, targetType, targetID, summary, metadata); err != nil && logger != nil {
					logger.Warn("record knowledge admin audit failed", "action", action, "target_id", targetID, "err", err)
				}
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
			ResyncBuiltinBundle: func(ctx context.Context) (knowledgedto.BootstrapSummary, error) {
				return svc.EnsureBuiltin(ctx, true)
			},
			QueryAdminEntries:     svc.QueryAdminEntries,
			CreateAdminEntry:      svc.CreateAdminEntry,
			UpdateAdminEntry:      svc.UpdateAdminEntry,
			DeleteAdminEntry:      svc.DeleteAdminEntry,
			ReviewSystemEntry:     svc.ReviewSystemEntry,
			BrowseAdminCategories: svc.BrowseAdminCategories,
			ImportAdminEntries:    svc.ImportAdminEntries,
		},
	}
}
