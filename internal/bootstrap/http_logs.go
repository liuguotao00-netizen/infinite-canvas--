package bootstrap

import (
	"context"

	generationapp "mfncanvas/internal/modules/generation/application"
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

func bindLogsHTTP(generationLogs generationapp.GenerationLogs) logshandler.Endpoints {
	return logshandler.Endpoints{
		GenerationLogUseCases: logshandler.GenerationLogUseCases{
			CurrentUserVideoGenerationLogs:       generationLogs.CurrentUserVideoGenerationLogs,
			SaveCurrentUserVideoGenerationLogs:   generationLogs.SaveCurrentUserVideoGenerationLogs,
			DeleteCurrentUserVideoGenerationLog:  generationLogs.DeleteCurrentUserVideoGenerationLog,
			DeleteCurrentUserVideoGenerationLogs: generationLogs.DeleteCurrentUserVideoGenerationLogs,
			CurrentUserImageGenerationLogs:       generationLogs.CurrentUserImageGenerationLogs,
			SaveCurrentUserImageGenerationLogs:   generationLogs.SaveCurrentUserImageGenerationLogs,
			DeleteCurrentUserImageGenerationLog:  generationLogs.DeleteCurrentUserImageGenerationLog,
			DeleteCurrentUserImageGenerationLogs: generationLogs.DeleteCurrentUserImageGenerationLogs,
		},
	}
}
