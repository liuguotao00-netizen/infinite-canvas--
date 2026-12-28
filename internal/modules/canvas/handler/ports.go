package canvas

import (
	context "context"
	json "encoding/json"
	io "io"
	canvas "mfncanvas/internal/modules/canvas"
	canvasdto "mfncanvas/internal/modules/canvas/dto"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	http "net/http"
	time "time"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Handler struct {
	WriteResourceFile         func(http.ResponseWriter, *http.Request, storagedto.Resource, string)
	Rates                     *canvas.RateLimiter
	UserFromContext           func(ctx context.Context) (AuthUser, bool)
	RealtimeHeartbeatInterval time.Duration
	RealtimePongWait          time.Duration
	// ShutdownCh 收到关闭信号时通知所有活跃画布 WebSocket 长连接体面发送 CloseGoingAway 并退出。
	ShutdownCh             <-chan struct{}
	CanvasProjectsUseCases CanvasProjectsUseCases
	CanvasVersionUseCases  CanvasVersionUseCases
	CanvasRealtimeUseCases CanvasRealtimeUseCases
	CanvasShareUseCases    CanvasShareUseCases
	CanvasTaskUseCases     CanvasTaskUseCases
	CanvasVideoUseCases    CanvasVideoUseCases
}

// CanvasVideoUseCases 是独立视频分析会话用例的显式绑定，底层共享 canvas.VideoAnalyses，不依赖 Agent。
type CanvasVideoUseCases struct {
	Start  func(ctx context.Context, owner string, upload io.Reader, videoURL string, verifyUploadEnd func() error) (canvas.CanvasVideoAnalysis, error)
	Frames func(ctx context.Context, owner string, id string, window canvas.CanvasVideoFrameWindow) (canvas.CanvasVideoAnalysisBatch, error)
	Close  func(owner string, id string)
}

type CanvasProjectsUseCases struct {
	CurrentUserCanvasProjectsPage   func(ctx context.Context, page int, pageSize int, search string, sort string) (canvassvc.CanvasLibraryPage, error)
	CurrentUserCanvasProject        func(ctx context.Context, canvasID string) (json.RawMessage, canvasdto.CanvasProject, error)
	CanvasSyncStatus                func(ctx context.Context, canvasID string) (canvassvc.CanvasSyncStatusView, error)
	CanvasOwnerKey                  func(ctx context.Context) (string, error)
	ChangeCanvasEditLease           func(ctx context.Context, canvasID string, req canvassvc.CanvasEditLeaseRequest) (canvassvc.CanvasEditLeaseResult, error)
	ApplyCanvasOperations           func(ctx context.Context, canvasID string, req canvassvc.CanvasOperationsRequest) (canvassvc.CanvasOperationsResult, error)
	RenameCanvasProject             func(ctx context.Context, canvasID string, title string) (json.RawMessage, error)
	DeleteCurrentUserCanvasProject  func(ctx context.Context, canvasID string) error
	DeleteCurrentUserCanvasProjects func(ctx context.Context, projectIDs []string) error
	ListCanvasHistory               func(ctx context.Context, canvasID string) (canvasdto.CanvasHistoryList, error)
	GetCanvasHistorySnapshot        func(ctx context.Context, canvasID string, snapshotID string) (canvasdto.CanvasSnapshotDetail, error)
	RestoreCanvasHistory            func(ctx context.Context, canvasID string, snapshotID string, expectedRevision int64) (canvassvc.CanvasOperationsResult, error)
	DuplicateCanvasProject          func(ctx context.Context, sourceID string, customTitle string) (canvassvc.CanvasProjectCloneSummary, error)
}

// CanvasVersionUseCases 是画布媒体版本历史用例的显式绑定。
type CanvasVersionUseCases struct {
	CanvasOwnerKey           func(ctx context.Context) (string, error)
	ListCanvasMediaVersions  func(ctx context.Context, canvasID string, nodeID string, page int, pageSize int) (canvassvc.CanvasMediaVersionPage, error)
	CreateCanvasMediaVersion func(ctx context.Context, canvasID string, req canvassvc.CanvasMediaVersionCreateRequest) (canvassvc.CanvasMediaVersionRecord, error)
	DeleteCanvasMediaVersion func(ctx context.Context, canvasID string, versionID string) error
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
	CloneSharedCanvasProject func(ctx context.Context, token string) (canvassvc.CanvasProjectCloneSummary, error)
}

type CanvasTaskUseCases struct {
	StopCanvasTask func(userID string, kind string, id string, workflow bool, source string) (bool, error)
}
