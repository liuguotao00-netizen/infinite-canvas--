package bootstrap

import (
	genmod "mfncanvas/internal/modules/generation"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationhandler "mfncanvas/internal/modules/generation/handler"
	generationsvc "mfncanvas/internal/modules/generation/service"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindGenerationHTTP(app generationapp.Service, runtime *genmod.Runtime) generationhandler.Endpoints {
	return generationhandler.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		TaskTextEventsUseCases: generationhandler.TaskTextEventsUseCases{
			GetUserTask:          app.GetUserTask,
			Runtime:              runtime,
			ListTaskTextDeltas:   app.ListTaskTextDeltas,
			TaskSummaryForOutput: app.TaskSummaryForOutput,
		},
		TasksUseCases: generationhandler.TasksUseCases{
			CreateTask:      app.CreateTask,
			ListTasksPublic: app.ListTasksPublic,
			BatchTasksPublic: func(userID string, ids []string) ([]generationsvc.TaskSummary, error) {
				return app.BatchTasksPublic(generationdto.TaskBatchQuery{UserID: userID, IDs: ids})
			},
			GetTask:          app.GetTask,
			DeleteTaskPublic: app.DeleteTaskPublic,
			RecoverTaskMedia: func(userID string, id string) (*generationdto.Task, error) {
				return app.RecoverTaskMedia(generationdto.MediaRecoveryInput{UserID: userID, TaskID: id})
			},
			TaskSummaryForOutput: app.TaskSummaryForOutput,
			CancelTask:           app.CancelTask,
		},
		VoiceStudioUseCases: generationhandler.VoiceStudioUseCases{
			ExecuteDirectVoiceDesign: app.ExecuteDirectVoiceDesign,
			ExecuteDirectVoiceClone:  app.ExecuteDirectVoiceClone,
		},
		ProductCardVisionUseCases: generationhandler.ProductCardVisionUseCases{
			AnalyzeProductCard: app.AnalyzeProductCard,
		},
		GenerationPolicyUseCases: generationhandler.GenerationPolicyUseCases{
			AdminGetGenerationPolicy:  app.AdminGetGenerationPolicy,
			AdminSaveGenerationPolicy: app.AdminSaveGenerationPolicy,
		},
	}
}
