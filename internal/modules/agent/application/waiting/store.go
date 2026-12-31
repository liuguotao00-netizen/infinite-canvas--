// Package waiting 实现 Agent 阻塞等待状态机、统一过期收口、零轮询媒体观察池与纯 DTO 恢复信封构造。
// 该子包仅依赖 dto、model、领域 service 与本包窄 Store 接口，
// 严禁导入 application 根包、repository、gorm、runtime 或 handler。
package waiting

import (
	"context"
	"log/slog"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

const (
	// ScanLimit 是过期等待分页扫描单页大小。
	ScanLimit = 100
	// ScanMaxPages 是单次扫描最大页数上限，防止单轮扫库无限循环。
	ScanMaxPages = 50
)

// Store 声明 waiting 子包所需的极窄持久化接口，由外部组合根将 *repository.Store 适配注入。
type Store interface {
	Transaction(ctx context.Context, fn func(tx Store) error) error

	CreateWaitingCall(ctx context.Context, w *agentmodel.WaitingCall) error
	GetWaitingCallByRunCall(ctx context.Context, runID, callID string) (*agentmodel.WaitingCall, bool, error)
	GetWaitingCallByApproval(ctx context.Context, approvalID string) (*agentmodel.WaitingCall, bool, error)
	ListActiveWaitingCallsForRun(ctx context.Context, runID string) ([]agentmodel.WaitingCall, error)
	ListUnconsumedReadyWaitingCallsForRun(ctx context.Context, runID string) ([]agentmodel.WaitingCall, error)
	PromoteApprovalWaitingToMediaTx(ctx context.Context, id, formID string, formVersion int64, kind, taskID, batchID string, expiresAt, now time.Time) (bool, error)
	MarkWaitingCallReady(ctx context.Context, id, formID string, formVersion int64, resumeJSON string, now time.Time) (bool, error)
	ExpireWaitingCall(ctx context.Context, id, formID string, formVersion int64, reason string, dueBefore time.Time) (bool, error)
	ExpiredWaitingCalls(ctx context.Context, now, afterExpiresAt time.Time, afterID string, limit int) ([]agentmodel.WaitingCall, error)

	ActionCards(ctx context.Context, userID, projectID, conversationID, approvalID string) ([]agentdto.ActionCard, error)
	FinishAction(ctx context.Context, attemptID, state, receipt string) error
	// ExpirePendingApprovalTx 在调用方事务内将到期仍 pending 的审批 CAS 置 expired（actor="system"）并关闭等待尝试。
	ExpirePendingApprovalTx(ctx context.Context, approvalID, intentID, reason string, now time.Time) (bool, error)

	LockRunForEvents(ctx context.Context, runID string) error
	GetRun(ctx context.Context, runID string) (*agentdto.AgentRun, bool, error)
	// CancelRunOnWaitingExpiredTx 在已锁 Run 的事务内原子写入 waiting_call/tool_deferred/run_status/run_cancelled 事件、
	// 关闭同 Run 残留活跃等待与未终态调用并将等待中的 Run 推进至 cancelled 终态，返回是否有新事件需要广播。
	CancelRunOnWaitingExpiredTx(ctx context.Context, runID string, w *agentmodel.WaitingCall, deferredCode, errorCode, message string, now time.Time) (bool, error)
	// ProjectWaitingDeferredTx 在非 API Run 或 Run 已终态/旧阶段等待过期时，仅补写该工具调用的 deferred 终态。
	ProjectWaitingDeferredTx(ctx context.Context, runID string, w *agentmodel.WaitingCall, deferredCode, message string, now time.Time) error
}

// RunLifecycleHooks 声明等待过期收口后的外部生命周期联动回调，
// 彻底取代 waitingStoreAdapter 反向持有 *application.Service 的隐式环。
type RunLifecycleHooks struct {
	// OnPublishRun 在等待过期取消 Run 事务提交后广播最新事件流。
	OnPublishRun func(runID string)
	// OnRunExpired 在等待过期提交后联动停用关联批量媒体（如 mediabatch.Runner.CloseAfterStop）。
	OnRunExpired func(ctx context.Context, runID string, w *agentmodel.WaitingCall)
	// OnScanError 记录过期扫描错误指标。
	OnScanError func()
}

// EngineDeps 聚合 waiting.Engine 所需依赖。
type EngineDeps struct {
	Store           Store
	Logger          *slog.Logger
	Hooks           RunLifecycleHooks
	DefaultMediaTTL time.Duration
}

// Engine 管理阻塞等待阶段登记、审批晋升媒体等待与唯一过期收口。
type Engine struct {
	store           Store
	logger          *slog.Logger
	hooks           RunLifecycleHooks
	defaultMediaTTL time.Duration
}

// NewEngine 构造 waiting.Engine。
func NewEngine(deps EngineDeps) *Engine {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ttl := deps.DefaultMediaTTL
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	return &Engine{
		store:           deps.Store,
		logger:          logger,
		hooks:           deps.Hooks,
		defaultMediaTTL: ttl,
	}
}
