package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

const accountDisabledCode = string(kernel.ReasonAccountDisabled)

// accountActive 复核账号是否仍存在且未停用；UserGuard 未注入（仅隔离单元测试）按活跃处理，
// 生产装配由 bootstrap 注入用户状态端口，查询失败必须显式返回。
func (s *Service) accountActive(ctx context.Context, userID string) (bool, error) {
	if s.ports.Governance.UserGuard == nil {
		return true, nil
	}
	return s.ports.Governance.UserGuard.IsUserActive(ctx, strings.TrimSpace(userID))
}

func accountDisabledError() *kernel.AppError {
	return kernel.NewBusinessError(kernel.ReasonAccountDisabled, "账号已被禁用或不存在")
}

// requireActiveAccount 在任何新模型步、工具执行、审批执行或建单续跑前复核账号状态。
func (s *Service) requireActiveAccount(ctx context.Context, userID string) error {
	active, err := s.accountActive(ctx, userID)
	if err != nil {
		return kernel.NewAppError(503, "账号状态暂不可用")
	}
	if !active {
		return accountDisabledError()
	}
	return nil
}

func accountDisabledToolResult() map[string]any {
	return agentservice.ToolErrorResult(accountDisabledCode, "账号已被禁用或不存在", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
}

func accountDisabledToolResponse() agentdto.BridgeToolResponse {
	return toolResponseFromResult(accountDisabledToolResult(), true)
}

// cancelRunForDisabledAccountTx 在调用方事务内把非终态 Run 收敛为 cancelled 并关闭等待/工具；
// 不调用外部进程/任务端口、不广播，不取消在途生成任务（任务侧只核对原结果）。
func cancelRunForDisabledAccountTx(ctx context.Context, tx *repository.Store, runID string, now time.Time) (bool, error) {
	_, hadEvents, err := withFencedRunTxStore(ctx, tx, runID, "", 0, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		if err := closeRunWaitsAndToolsTx(ctx, tx, runID, accountDisabledCode, now, emit); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{
			Status: agentdto.RunStatusCancelled, Revision: run.Revision + 1, ErrorCode: accountDisabledCode, Error: "账号已被禁用或不存在",
		}); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventRunCancelled, agentdto.RunErrorPayload{Code: accountDisabledCode, Error: "账号已被禁用或不存在"}); err != nil {
			return nil, err
		}
		return map[string]any{
			"status": agentdto.RunStatusCancelled, "completed_at": now, "active_task_id": "",
			"error_code": accountDisabledCode, "error": "账号已被禁用或不存在",
			"lease_owner": "", "lease_expires_at": nil,
			"waiting_call_id": "", "resume_waiting_call_id": "", "resume_epoch": int64(0),
		}, nil
	})
	return hadEvents, err
}

// cancelRunForDisabledAccount 以独立事务取消非终态 Run，提交后广播事件并停止本机运行进程；幂等，不取消在途任务。
func (s *Service) cancelRunForDisabledAccount(ctx context.Context, runID string) error {
	now := time.Now().UTC()
	var hadEvents bool
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		var cancelErr error
		hadEvents, cancelErr = cancelRunForDisabledAccountTx(ctx, tx, runID, now)
		return cancelErr
	})
	if err != nil {
		if errors.Is(err, ErrRunClosed) || errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if hadEvents {
		s.broker.Publish(runID)
	}
	s.stopRunProcess(runID)
	return nil
}

// remoteRunCanceller 抽象具备跨实例远程取消能力的运行时（例如 RemoteRunner）。
type remoteRunCanceller interface {
	CancelRunRemote(runID string) bool
}

// cancelRunnerSession 优先取消本机活跃会话；本机未命中时若运行时支持跨实例取消，则广播并通知远端立即取消。
func cancelRunnerSession(runner runtime.Runner, runID string) {
	if runner == nil {
		return
	}
	if proc, exists := runner.ActiveSession(runID); exists && proc != nil {
		proc.Cancel()
		return
	}
	if remote, ok := runner.(remoteRunCanceller); ok {
		remote.CancelRunRemote(runID)
	}
}

func (s *Service) stopRunProcess(runID string) {
	cancelRunnerSession(s.ports.Runtime.Processes, runID)
}
