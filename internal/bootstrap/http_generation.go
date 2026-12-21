package bootstrap

import (
	context "context"

	genmod "mfncanvas/internal/modules/generation"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationhandler "mfncanvas/internal/modules/generation/handler"
	generationsvc "mfncanvas/internal/modules/generation/service"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindGenerationHTTP(app generationapp.Service, runtime *genmod.Runtime) generationhandler.Endpoints {
	return generationhandler.Endpoints{
		UserFromContext: func(ctx context.Context) (generationhandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		TaskTextEventsUseCases: generationhandler.TaskTextEventsUseCases{
			GetUserTask:          app.GetUserTask,
			Runtime:              runtime,
			ListTaskTextDeltas:   app.ListTaskTextDeltas,
			TaskSummaryForOutput: app.TaskSummaryForOutput,
		},
		TasksUseCases: generationhandler.TasksUseCases{
			CreateTask: func(ctx context.Context, actor generationhandler.AuthUser, req generationsvc.CreateTaskRequest) (*generationsvc.CreateTaskResult, error) {
				return app.CreateTask(ctx, generationActorFromAuthUser(actor), req)
			},
			ListTasksPublic: app.ListTasksPublic,
			BatchTasksPublic: func(userID string, ids []string) ([]generationsvc.TaskSummary, error) {
				return app.BatchTasksPublic(generationdto.TaskBatchQuery{UserID: userID, IDs: ids})
			},
			GetTask: func(ctx context.Context, actor generationhandler.AuthUser, id string) (*generationsvc.CreateTaskResult, error) {
				return app.GetTask(ctx, generationActorFromAuthUser(actor), id)
			},
			DeleteTaskPublic: app.DeleteTaskPublic,
			RecoverTaskMedia: func(userID string, id string) (*generationdto.Task, error) {
				return app.RecoverTaskMedia(generationdto.MediaRecoveryInput{UserID: userID, TaskID: id})
			},
			TaskSummaryForOutput: app.TaskSummaryForOutput,
			CancelTask: func(actor generationhandler.AuthUser, id string) error {
				return app.CancelTask(generationActorFromAuthUser(actor), id)
			},
		},
	}
}

func generationActorFromAuthUser(actor generationhandler.AuthUser) generationapp.Actor {
	return actor.Actor()
}
