package bootstrap

import (
	canvasapp "mfncanvas/internal/modules/canvas/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"

	gorm "gorm.io/gorm"

	authsvc "mfncanvas/internal/modules/auth/service"
	"mfncanvas/internal/modules/auth/sessionhttp"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"

	context "context"
	"errors"

	json "encoding/json"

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
		Rates:             canvas.NewRateLimiter(redisManager), Videos: videos,
		UserFromContext: func(ctx context.Context) (canvashandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		CanvasProjectsUseCases: canvashandler.CanvasProjectsUseCases{
			CurrentUserCanvasProjectsPage: projects.CurrentUserCanvasProjectsPage,
			CurrentUserCanvasProject: func(ctx context.Context, canvasID string) (json.RawMessage, canvashandler.CanvasProject, error) {
				result0, result1, result2 := projects.CurrentUserCanvasProject(ctx, canvasID)
				return result0, canvashandler.CanvasProject(result1), result2
			},
			CanvasSyncStatus:                projects.CanvasSyncStatus,
			CanvasOwnerKey:                  projects.OwnerKey,
			ChangeCanvasEditLease:           projects.ChangeCanvasEditLease,
			ApplyCanvasOperations:           projects.ApplyCanvasOperations,
			RenameCanvasProject:             projects.RenameCanvasProject,
			DeleteCurrentUserCanvasProject:  projects.DeleteCurrentUserCanvasProject,
			DeleteCurrentUserCanvasProjects: projects.DeleteCurrentUserCanvasProjects,
		},
		CanvasRealtimeUseCases: canvashandler.CanvasRealtimeUseCases{
			CanvasOwnerKey:     projects.OwnerKey,
			OpenCanvasRealtime: projects.OpenCanvasRealtime,
			CanvasProjectExists: func(ownerKey string, canvasID string) error {
				return canvassvc.CanvasProjectExists(store, ownerKey, canvasID)
			},
			RevalidateSession: func(ctx context.Context, r *nethttp.Request, ownerKey string) error {
				return revalidateCanvasRealtimeSession(ctx, store, redisManager, r, ownerKey)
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
		},
		CanvasTaskUseCases: canvashandler.CanvasTaskUseCases{
			StopCanvasTask: func(userID string, kind string, id string, workflow bool, source string) (bool, error) {
				return generationApp.StopCanvasTask(generationdto.CanvasTaskStopInput{
					UserID: userID, Kind: kind, ID: id, Workflow: workflow, Source: source,
				})
			},
		},
	}
}

// revalidateCanvasRealtimeSession 在实时连接心跳/定时复查时重验登录凭证、会话未撤销与账号未禁用。
func revalidateCanvasRealtimeSession(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, r *nethttp.Request, ownerKey string) error {
	token, _, tokenErr := sessionhttp.ParseRequestToken(r)
	if tokenErr != nil || token == "" {
		return errors.New("登录状态已失效")
	}
	userID, ok := authsvc.ActiveUserIDContext(ctx, store, redisManager, token)
	if !ok || userID == "" || userID != ownerKey {
		return errors.New("登录状态已失效")
	}
	user, found, err := userssvc.GetUserByID(store, userID)
	if err != nil {
		return err
	}
	if !found || user.Status == usersdto.UserStatusBan {
		return errors.New("账号已被禁用")
	}
	return nil
}
