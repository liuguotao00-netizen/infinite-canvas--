package canvas

import (
	context "context"
	json "encoding/json"
	canvas "mfncanvas/internal/modules/canvas"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	http "net/http"
	time "time"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Handler struct {
	WriteResourceFile         func(http.ResponseWriter, *http.Request, storagedto.Resource, string)
	Rates                     *canvas.RateLimiter
	Videos                    *canvas.VideoAnalyses
	UserFromContext           func(ctx context.Context) (AuthUser, bool)
	RealtimeHeartbeatInterval time.Duration
	CanvasProjectsUseCases    CanvasProjectsUseCases
	CanvasRealtimeUseCases    CanvasRealtimeUseCases
	CanvasShareUseCases       CanvasShareUseCases
	CanvasTaskUseCases        CanvasTaskUseCases
}

type CanvasProjectsUseCases struct {
	CurrentUserCanvasProjectsPage   func(ctx context.Context, page int, pageSize int, search string, sort string) (canvassvc.CanvasLibraryPage, error)
	CurrentUserCanvasProject        func(ctx context.Context, canvasID string) (json.RawMessage, CanvasProject, error)
	CanvasSyncStatus                func(ctx context.Context, canvasID string) (canvassvc.CanvasSyncStatusView, error)
	CanvasOwnerKey                  func(ctx context.Context) (string, error)
	ChangeCanvasEditLease           func(ctx context.Context, canvasID string, req canvassvc.CanvasEditLeaseRequest) (canvassvc.CanvasEditLeaseResult, error)
	ApplyCanvasOperations           func(ctx context.Context, canvasID string, req canvassvc.CanvasOperationsRequest) (canvassvc.CanvasOperationsResult, error)
	RenameCanvasProject             func(ctx context.Context, canvasID string, title string) (json.RawMessage, error)
	DeleteCurrentUserCanvasProject  func(ctx context.Context, canvasID string) error
	DeleteCurrentUserCanvasProjects func(ctx context.Context, projectIDs []string) error
}

type CanvasRealtimeUseCases struct {
	CanvasOwnerKey      func(ctx context.Context) (string, error)
	OpenCanvasRealtime  func(ctx context.Context, ownerKey string, canvasID string) (*canvas.RealtimeSession, []canvas.CanvasPresence, error)
	CanvasProjectExists func(ownerKey string, canvasID string) error
	RevalidateSession   func(ctx context.Context, r *http.Request, ownerKey string) error
}

type CanvasShareUseCases struct {
	CanvasShareStatusForUser func(userID string, projectID string) (canvassvc.CanvasShareStatus, error)
	CreateCanvasShare        func(userID string, projectID string, req canvassvc.CanvasShareRequest) (canvassvc.CanvasShareStatus, error)
	DeleteCanvasShare        func(userID string, projectID string) error
	PublicCanvasShareByToken func(token string) (canvassvc.PublicCanvasShare, error)
	SharedCanvasResource     func(token string, resourceID string) (storagedto.Resource, error)
}

type CanvasTaskUseCases struct {
	StopCanvasTask func(userID string, kind string, id string, workflow bool, source string) (bool, error)
}
