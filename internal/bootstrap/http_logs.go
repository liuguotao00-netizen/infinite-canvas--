package bootstrap

import (
	"context"

	generationapp "mfncanvas/internal/modules/generation/application"
	logsapp "mfncanvas/internal/modules/logs/application"
	logshandler "mfncanvas/internal/modules/logs/handler"
	userssvc "mfncanvas/internal/modules/users/service"

	"gorm.io/gorm"
)

func newGenerationLogs(store *gorm.DB) generationapp.GenerationLogs {
	return generationapp.NewGenerationLogs(store, func(ctx context.Context) (string, bool) {
		user, ok := userssvc.UserFromContext(ctx)
		return user.ID, ok
	})
}

func bindLogsHTTP(generationLogs generationapp.GenerationLogs, logsApp logsapp.Service) logshandler.Endpoints {
	return logshandler.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		GenerationLogUseCases: logshandler.GenerationLogUseCases{
			CurrentUserVideoGenerationLogs:       generationLogs.CurrentUserVideoGenerationLogs,
			SaveCurrentUserVideoGenerationLogs:   generationLogs.SaveCurrentUserVideoGenerationLogs,
			DeleteCurrentUserVideoGenerationLogs: generationLogs.DeleteCurrentUserVideoGenerationLogs,
			CurrentUserImageGenerationLogs:       generationLogs.CurrentUserImageGenerationLogs,
			SaveCurrentUserImageGenerationLogs:   generationLogs.SaveCurrentUserImageGenerationLogs,
			DeleteCurrentUserImageGenerationLogs: generationLogs.DeleteCurrentUserImageGenerationLogs,
		},
		ClientDiagnosticUseCases: logshandler.ClientDiagnosticUseCases{
			CreateClientDiagnosticReport:   logsApp.CreateClientDiagnosticReport,
			ListClientDiagnosticReports:    logsApp.ListClientDiagnosticReports,
			GetClientDiagnosticReport:      logsApp.GetClientDiagnosticReport,
			CleanupClientDiagnosticReports: logsApp.CleanupClientDiagnosticReports,
		},
	}
}
