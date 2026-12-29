// Package payment 实现 Agent 付费媒体授权、轮次硬预算、重报价与建单回执落库用例。
// 该子包仅依赖 dto、model、领域 service、toolcatalog 与本包窄 Store 接口，
// 严禁导入 application 根包、repository、gorm、runtime 或 handler。
package payment

import (
	"context"
	"log/slog"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// Store 声明 payment 子包所需的极窄持久化接口，由外部组合根将 *repository.Store 适配注入。
type Store interface {
	Transaction(ctx context.Context, fn func(tx Store) error) error

	Permission(ctx context.Context, userID, projectID, conversationID string) (agentdto.SessionPermission, error)
	GetRun(ctx context.Context, runID string) (*agentdto.AgentRun, bool, error)
	GetTurnBudget(ctx context.Context, scopeKey string) (*agentmodel.TurnBudget, bool, error)
	GetTurnBudgetForUpdate(ctx context.Context, scopeKey string) (*agentmodel.TurnBudget, bool, error)
	CreateTurnBudgetIfAbsent(ctx context.Context, budget *agentmodel.TurnBudget) (bool, error)
	UpdateTurnBudgetCAS(ctx context.Context, scopeKey string, expectedVersion int64, updates map[string]any) (bool, error)

	ActionCards(ctx context.Context, userID, projectID, conversationID, approvalID string) ([]agentdto.ActionCard, error)
	SupersedeAction(ctx context.Context, old, next agentdto.ActionCard, reason string, now time.Time) error
	ConsumePayment(ctx context.Context, unit any, card agentdto.ActionCard) error
	FinishAction(ctx context.Context, attemptID, state, receipt string) error
	MarkObserved(ctx context.Context, attemptID, state, receipt string) error

	// IncrementRunMediaCountTx 在当前事务内以 LockRunForEvents + UpdateRunCAS 原子累加
	// Run 的 GeneratedMediaTasks 与 GeneratedVideoSecs，禁止整行覆写未投影字段。
	IncrementRunMediaCountTx(ctx context.Context, runID string, deltaTasks, deltaVideoSecs int) error
}

// ToolExecutor 抽象媒体预检与已审批提交能力，避免 payment 子包依赖 application/tools。
type ToolExecutor interface {
	PreviewMedia(ctx context.Context, input MediaPreviewInput) (MediaPreviewOutput, error)
	SubmitApproved(ctx context.Context, intent agentdto.ActionIntent, req agentdto.MediaTaskRequest) (map[string]any, error)
}

// Hooks 声明组合根注入的跨子域窄回调，保持 payment 子包边界清晰。
type Hooks struct {
	RequireActiveAccount       func(ctx context.Context, userID string) error
	LoadToolPolicy             func(ctx context.Context, runID, userID, scene string) (agentdto.ToolPolicy, error)
	FreezeStep                 func(ctx context.Context, parent agentdto.ActionIntent, now time.Time) (agentdto.ActionCard, error)
	ParseRunMediaCounts        func(stateJSON string) (tasks int, videoSecs int, err error)
	OnWaitingStagePending      func(ctx context.Context, runID string, next *agentdto.ActionCard, now time.Time)
	OnMediaMutationNotUndoable func(ctx context.Context, intent agentdto.ActionIntent)
	OnRefreshCheckpoint        func(ctx context.Context, userID, projectID, conversationID string)
	// ReviseBatch 委托批量并发媒体审批卡（generate_media_batch）的重报价与封顶重算。
	ReviseBatch func(ctx context.Context, old agentdto.ActionCard, parent agentdto.ActionIntent, req agentdto.ActionEditRequest, project agentdto.CanvasProjectSnapshot) (agentdto.ActionCard, error)
}

// Deps 聚合 payment.Service 所需的全部窄依赖。
type Deps struct {
	Store    Store
	Canvas   agentdto.CanvasPort
	Media    agentdto.MediaTaskPort
	Usage    agentdto.TurnUsagePort
	Executor ToolExecutor
	Hooks    Hooks
	Logger   *slog.Logger
}

// Service 提供付费媒体授权决策、轮次预算、重报价与建单回执落库用例。
type Service struct {
	store    Store
	canvas   agentdto.CanvasPort
	media    agentdto.MediaTaskPort
	usage    agentdto.TurnUsagePort
	executor ToolExecutor
	hooks    Hooks
	logger   *slog.Logger
}

// New 构造 payment.Service。
func New(deps Deps) *Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:    deps.Store,
		canvas:   deps.Canvas,
		media:    deps.Media,
		usage:    deps.Usage,
		executor: deps.Executor,
		hooks:    deps.Hooks,
		logger:   logger,
	}
}
