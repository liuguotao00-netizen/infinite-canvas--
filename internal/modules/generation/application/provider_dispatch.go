package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// ensureProviderDispatchSending 在向上游创建任务/调用模型前持久化 provider_dispatch_state=sending 与稳定提交键。
// 写状态失败或租约已被其他 worker 接管时返回错误，调用方必须中止本次请求，绝不继续请求上游。
// 非任务调用（ctx 无 MediaExecution）直接放行。
func (svc Service) ensureProviderDispatchSending(store *gorm.DB, ctx context.Context) error {
	if store == nil || ctx == nil {
		return nil
	}
	execution, ok := ctx.Value(generationsvc.MediaExecutionTaskKey{}).(generationsvc.MediaExecution)
	if !ok || execution.Task == nil || strings.TrimSpace(execution.Task.ID) == "" {
		return nil
	}
	task := execution.Task
	key := strings.TrimSpace(task.ProviderSubmitKey)
	if key == "" {
		key = uuid.NewString()
	}
	if owner := strings.TrimSpace(execution.LeaseOwner); owner != "" {
		if err := generationsvc.BeginProviderDispatch(store, task.ID, owner, key); err != nil {
			return err
		}
	} else if err := generationsvc.PersistProviderSubmitKey(store, task.ID, key); err != nil {
		return err
	}
	task.ProviderSubmitKey = key
	task.ProviderDispatchState = generationdto.ProviderDispatchSending
	return nil
}

// markProviderDispatchRejected 在收到上游明确未受理（4xx 业务拒绝，含 429，排除 408/409/425）时把 sending 回退为 pending，
// 使后续只针对“确认未受理”的场景允许切线或退款；失租返回 ErrTaskStateConflict 由旧代次直接退出。
func (svc Service) markProviderDispatchRejected(store *gorm.DB, ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if tracker := directDispatchFromContext(ctx); tracker != nil {
		tracker.markRejected()
	}
	if store == nil {
		return nil
	}
	execution, ok := ctx.Value(generationsvc.MediaExecutionTaskKey{}).(generationsvc.MediaExecution)
	if !ok || execution.Task == nil || strings.TrimSpace(execution.Task.ID) == "" {
		return nil
	}
	task := execution.Task
	key := strings.TrimSpace(task.ProviderSubmitKey)
	if key == "" {
		return nil
	}
	if owner := strings.TrimSpace(execution.LeaseOwner); owner != "" {
		if err := generationsvc.MarkProviderDispatchRejected(store, task.ID, owner, key); err != nil {
			return err
		}
	} else if err := generationsvc.MarkProviderDispatchRejectedUnleased(store, task.ID, key); err != nil {
		return err
	}
	task.ProviderDispatchState = generationdto.ProviderDispatchPending
	return nil
}

// isDefinitiveProviderRejection 判断上游是否明确未受理创建请求：唯一规则来自 taskstate.IsDefinitiveRejectionStatus，
// 仅明确 4xx 业务拒绝（含 429 限流拒绝，排除 408/409/425）；5xx、网络错误、超时与解析失败一律保持未知，禁止据此退款或切线。
func isDefinitiveProviderRejection(err error) bool {
	var statusErr generationsvc.ProtocolHTTPStatusError
	if !errors.As(err, &statusErr) {
		return false
	}
	return taskstate.IsDefinitiveRejectionStatus(statusErr.StatusCode)
}
