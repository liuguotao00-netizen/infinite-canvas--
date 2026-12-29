package stuckguard

import (
	"context"
	"log/slog"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// DefaultIdleTimeout 是无在途子任务且无任何新进展时的默认静默终止阈值。
const DefaultIdleTimeout = 5 * time.Minute

// FailureMessage 是静默卡死自动终止后写回 Run 的用户可读说明。
const FailureMessage = "运行超过 5 分钟无任何新进展且无在途任务，已自动终止并释放并发槽位，请重试"

// CheckInput 是静默卡死判定所需的极窄只读投影与操作端口，避免耦合 *application.Service。
type CheckInput struct {
	Run                 *agentdto.AgentRun
	StateUpdatedAt      time.Time
	Step                int
	HasActiveTasks      bool
	Now                 time.Time
	Timeout             time.Duration
	Logger              *slog.Logger
	LatestEventTime     func(ctx context.Context, runID string) (time.Time, bool, error)
	HasPending          func(ctx context.Context, userID, runID string) (bool, error)
	HasActiveMediaBatch func(ctx context.Context, runID string) (bool, error)
	TerminateRun        func(runID, owner string, epoch int64, code, message string) error
	OnTerminated        func(runID string)
}

// CheckAndTerminate 识别“租约仍在续期但长时间无实质业务进展且无在途子任务”的静默卡死 Run：
// 严格排除等待态（WaitingCallID 非空）、在途媒体任务与待审批/待观察动作（HasPending），
// 仅以实质进展时间 max(StateUpdatedAt, LatestEventTime)（零值回退 CreatedAt）判定，绝不被心跳 updated_at 掩盖。
func CheckAndTerminate(ctx context.Context, in CheckInput) bool {
	run := in.Run
	if run == nil || run.Status != agentdto.RunStatusRunning {
		return false
	}
	if strings.TrimSpace(run.WaitingCallID) != "" || strings.TrimSpace(run.ActiveTaskID) != "" || in.HasActiveTasks {
		return false
	}
	if run.LeaseOwner == "" || run.LeaseEpoch <= 0 {
		return false
	}
	timeout := in.Timeout
	if timeout <= 0 {
		timeout = DefaultIdleTimeout
	}
	lastActivity := in.StateUpdatedAt
	if in.LatestEventTime != nil {
		latestEventAt, hasEvent, err := in.LatestEventTime(ctx, run.ID)
		if err != nil {
			return false
		}
		if hasEvent && latestEventAt.After(lastActivity) {
			lastActivity = latestEventAt
		}
	}
	if lastActivity.IsZero() {
		lastActivity = run.CreatedAt
	}
	if in.Now.Sub(lastActivity) < timeout {
		return false
	}
	if in.HasPending != nil {
		pending, err := in.HasPending(ctx, run.UserID, run.ID)
		if err != nil || pending {
			return false
		}
	}
	if in.HasActiveMediaBatch != nil {
		activeBatch, err := in.HasActiveMediaBatch(ctx, run.ID)
		if err != nil || activeBatch {
			return false
		}
	}
	if in.Logger != nil {
		in.Logger.WarnContext(ctx, "agent run stuck idle without active tasks, terminating",
			"run_id", run.ID,
			"user_id", run.UserID,
			"step", in.Step,
			"lease_owner", run.LeaseOwner,
			"lease_epoch", run.LeaseEpoch,
			"idle_seconds", int64(in.Now.Sub(lastActivity).Seconds()),
		)
	}
	if in.TerminateRun == nil {
		return false
	}
	if err := in.TerminateRun(run.ID, run.LeaseOwner, run.LeaseEpoch, "run_stuck_idle", FailureMessage); err != nil {
		if in.Logger != nil {
			in.Logger.WarnContext(ctx, "terminate stuck idle agent run failed", "run_id", run.ID, "err", err)
		}
		return false
	}
	if in.OnTerminated != nil {
		in.OnTerminated(run.ID)
	}
	return true
}
