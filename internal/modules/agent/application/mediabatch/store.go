// Package mediabatch 实现批量并发媒体生成准备、托管并发调度与批控（status/cancel/continue/retry）。
// 该子包仅依赖 dto、model、领域 service 与本包窄 Store 接口，
// 严禁导入 application 根包、repository、gorm、runtime 或 handler。
package mediabatch

import (
	"context"
	"log/slog"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// Store 声明 mediabatch 子包所需的极窄持久化接口，由外部组合根将 *repository.Store 适配注入。
type Store interface {
	CreateMediaBatchTx(ctx context.Context, row *agentmodel.MediaBatch) error
	GetMediaBatch(ctx context.Context, id string) (*agentmodel.MediaBatch, bool, error)
	GetMediaBatchByApproval(ctx context.Context, approvalID string) (*agentmodel.MediaBatch, bool, error)
	LatestMediaBatchByRun(ctx context.Context, runID string) (*agentmodel.MediaBatch, bool, error)
	ListNonDoneMediaBatchesByRun(ctx context.Context, runID string) ([]agentmodel.MediaBatch, error)
	ListActiveMediaBatches(ctx context.Context, limit int) ([]agentmodel.MediaBatch, error)
	UpdateMediaBatchCAS(ctx context.Context, id string, expectedRevision int64, updates map[string]any) (bool, error)
	ClaimMediaBatchLease(ctx context.Context, batchID, owner string, ttl time.Duration, now time.Time) (bool, error)
	RenewMediaBatchLease(ctx context.Context, batchID, owner string, ttl time.Duration, now time.Time) (bool, error)
	GetRun(ctx context.Context, runID string) (*agentdto.AgentRun, bool, error)
	ActionCards(ctx context.Context, userID, projectID, conversationID, approvalID string) ([]agentdto.ActionCard, error)
	ClaimAction(ctx context.Context, card agentdto.ActionCard, now time.Time) (bool, error)
	FinishAction(ctx context.Context, attemptID, state, receipt string) error
}

// Hooks 声明组合根注入的提交、对账、观察、事件推送、审批收敛与唤醒回调。
type Hooks struct {
	// SubmitItem 在事务外提交单条媒体生成任务（建单+占节点），直接使用已落盘的 item.ClientTaskID，返回上游 taskID。
	SubmitItem func(ctx context.Context, batch *agentmodel.MediaBatch, item *BatchItem) (taskID string, err error)
	// ReconcileSubmittingItem 在崩溃重启恢复遇到 submitting 过渡态条目时，按已落盘的 item.ClientTaskID 幂等查单对账：
	//   - foundTask=true && done=true：上游任务已终态并完成画布回写；
	//   - foundTask=true && done=false：上游任务已成功建单在途，直接回填 taskID 并转为 submitted；
	//   - foundTask=false：确认上游从未建单成功，安全收敛为 failed（绝不静默重发）。
	ReconcileSubmittingItem func(ctx context.Context, batch *agentmodel.MediaBatch, item *BatchItem) (taskID, status, errMsg string, done, foundTask bool, err error)
	// ObserveItem 观察单条已提交任务并在终态时回写画布，返回终态状态（succeeded|failed|cancelled）、错误信息与是否已终态。
	ObserveItem func(ctx context.Context, batch *agentmodel.MediaBatch, item *BatchItem) (status string, errMsg string, done bool, err error)
	// EmitProgress 推送 media_batch_progress 事件（全量或增量）。
	EmitProgress func(ctx context.Context, runID string, payload agentdto.MediaBatchProgressPayload)
	// FinishBatchApproval 在批次进入 phase="done" 时同步收敛关联审批卡的 ActionAttempt，解除 409 删除死锁。
	FinishBatchApproval func(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem)
	// WakeRun 在 canary_done 或 done 时唤醒未终态 Run；已取消/终态 Run 由调用方或 Runner 守卫绝不唤醒。
	WakeRun func(ctx context.Context, batch *agentmodel.MediaBatch, reason string)
}

// Deps 聚合 mediabatch.Service 所需的全部窄依赖。
type Deps struct {
	Store            Store
	Canvas           agentdto.CanvasPort
	Media            agentdto.MediaTaskPort
	ActiveTaskBudget agentdto.ActiveTaskBudgetPort
	Hooks            Hooks
	Logger           *slog.Logger
	LeaseOwner       string
	LeaseTTL         time.Duration
	FastInterval     time.Duration
	SlowInterval     time.Duration
	SlowAfterTicks   int
	RetryBackoffBase time.Duration
}

// Service 聚合批量媒体准备、重报价、托管调度与批控能力。
type Service struct {
	store            Store
	canvas           agentdto.CanvasPort
	media            agentdto.MediaTaskPort
	activeTaskBudget agentdto.ActiveTaskBudgetPort
	hooks            Hooks
	logger           *slog.Logger
	runner           *Runner
}

// New 构造 mediabatch.Service 及其托管并发调度器 Runner。
func New(deps Deps) *Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Service{
		store:            deps.Store,
		canvas:           deps.Canvas,
		media:            deps.Media,
		activeTaskBudget: deps.ActiveTaskBudget,
		hooks:            deps.Hooks,
		logger:           logger,
	}
	s.runner = NewRunner(RunnerDeps{
		Store:            deps.Store,
		Media:            deps.Media,
		ActiveTaskBudget: deps.ActiveTaskBudget,
		Hooks:            deps.Hooks,
		Logger:           logger,
		LeaseOwner:       deps.LeaseOwner,
		LeaseTTL:         deps.LeaseTTL,
		FastInterval:     deps.FastInterval,
		SlowInterval:     deps.SlowInterval,
		SlowAfterTicks:   deps.SlowAfterTicks,
		RetryBackoffBase: deps.RetryBackoffBase,
	})
	return s
}

// FinishBatchApproval 在批次进入 phase="done" 时同步收敛关联审批卡的 ActionAttempt，
// 彻底解除会话与画布删除时的 409 ErrPaymentUnresolved 死锁。
func (s *Service) FinishBatchApproval(ctx context.Context, batch *agentmodel.MediaBatch, items []BatchItem) {
	if s == nil || s.runner == nil {
		return
	}
	s.runner.FinishBatchApproval(ctx, batch, items)
}

// Runner 返回托管并发调度器实例，供组合根桥接 NotifyTaskDone、RecoverActiveBatches 与 Close。
func (s *Service) Runner() *Runner {
	return s.runner
}
