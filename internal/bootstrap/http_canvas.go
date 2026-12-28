package bootstrap

import (
	canvasapp "mfncanvas/internal/modules/canvas/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"

	gorm "gorm.io/gorm"

	canvassvc "mfncanvas/internal/modules/canvas/service"
	userssvc "mfncanvas/internal/modules/users/service"

	context "context"

	authsvc "mfncanvas/internal/modules/auth/service"
	canvas "mfncanvas/internal/modules/canvas"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"

	canvashandler "mfncanvas/internal/modules/canvas/handler"
	platformredis "mfncanvas/internal/platform/redis"
	nethttp "net/http"

	storagehandler "mfncanvas/internal/modules/storage/handler"
)

func bindCanvasHTTP(store *gorm.DB, storageService storagesvc.Service, generationApp generationapp.Service, projects canvasapp.CanvasProjects, videos *canvas.VideoAnalyses, storageHTTP storagehandler.Endpoints, redisManager *platformredis.Manager) canvashandler.Handler {
	return canvashandler.Handler{
		WriteResourceFile: storageHTTP.WriteResourceFile,
		Rates:             canvas.NewRateLimiter(redisManager),
		UserFromContext:   userssvc.UserFromContext,
		CanvasProjectsUseCases: canvashandler.CanvasProjectsUseCases{
			CurrentUserCanvasProjectsPage:   projects.CurrentUserCanvasProjectsPage,
			CurrentUserCanvasProject:        projects.CurrentUserCanvasProject,
			CanvasSyncStatus:                projects.CanvasSyncStatus,
			CanvasOwnerKey:                  projects.OwnerKey,
			ChangeCanvasEditLease:           projects.ChangeCanvasEditLease,
			ApplyCanvasOperations:           projects.ApplyCanvasOperations,
			RenameCanvasProject:             projects.RenameCanvasProject,
			DeleteCurrentUserCanvasProject:  projects.DeleteCurrentUserCanvasProject,
			DeleteCurrentUserCanvasProjects: projects.DeleteCurrentUserCanvasProjects,
			ListCanvasHistory:               projects.ListCanvasHistory,
			GetCanvasHistorySnapshot:        projects.GetCanvasHistorySnapshot,
			RestoreCanvasHistory:            projects.RestoreCanvasHistory,
			DuplicateCanvasProject:          projects.DuplicateCanvasProject,
		},
		CanvasVersionUseCases: canvashandler.CanvasVersionUseCases{
			CanvasOwnerKey:           projects.OwnerKey,
			ListCanvasMediaVersions:  projects.ListCanvasMediaVersions,
			CreateCanvasMediaVersion: projects.CreateCanvasMediaVersion,
			DeleteCanvasMediaVersion: projects.DeleteCanvasMediaVersion,
		},
		CanvasRealtimeUseCases: canvashandler.CanvasRealtimeUseCases{
			CanvasOwnerKey:     projects.OwnerKey,
			OpenCanvasRealtime: projects.OpenCanvasRealtime,
			CanvasProjectExists: func(ownerKey string, canvasID string) error {
				return canvassvc.CanvasProjectExists(store, ownerKey, canvasID)
			},
			RevalidateSession: func(ctx context.Context, r *nethttp.Request, ownerKey string) error {
				return authsvc.RevalidateRealtimeSession(ctx, store, redisManager, r, ownerKey)
			},
		},
		CanvasShareUseCases: canvashandler.CanvasShareUseCases{
			CanvasShareStatusForUser: func(userID string, projectID string) (canvassvc.CanvasShareStatus, error) {
				return canvassvc.CanvasShareStatusForUser(store, userID, projectID)
			},
			CreateCanvasShare: func(userID string, projectID string, req canvassvc.CanvasShareRequest) (canvassvc.CanvasShareStatus, error) {
				return canvassvc.CreateCanvasShare(store, userID, projectID, req)
			},
			DeleteCanvasShare: func(userID string, projectID string) error {
				return canvassvc.DeleteCanvasShare(store, userID, projectID)
			},
			PublicCanvasShareByToken: func(token string) (canvassvc.PublicCanvasShare, error) {
				return canvassvc.PublicCanvasShareByToken(store, token)
			},
			SharedCanvasResource: func(token string, resourceID string) (storagedto.Resource, error) {
				owner, err := projects.SharedResourceOwner(token, resourceID)
				if err != nil {
					return storagedto.Resource{}, err
				}
				return storageService.GetReadyResource(owner, resourceID)
			},
			CloneSharedCanvasProject: func(ctx context.Context, token string) (canvassvc.CanvasProjectCloneSummary, error) {
				return projects.CloneSharedCanvasProject(ctx, &storageService, token)
			},
		},
		CanvasTaskUseCases: canvashandler.CanvasTaskUseCases{
			StopCanvasTask: func(userID string, kind string, id string, workflow bool, source string) (bool, error) {
				return generationApp.StopCanvasTask(generationdto.CanvasTaskStopInput{
					UserID: userID, Kind: kind, ID: id, Workflow: workflow, Source: source,
				})
			},
		},
		CanvasVideoUseCases: canvashandler.CanvasVideoUseCases{
			Start:  videos.Start,
			Frames: videos.Frames,
			Close:  videos.End,
		},
	}
}
