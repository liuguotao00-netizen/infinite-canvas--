package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// isSentProviderDispatchState 判断发送阶段是否已进入不可盲目重排重发的位置：
// sending（请求可能已发出）、accepted（已受理但未拿到/未绑定 ID）、unknown（结果未知）。
func isSentProviderDispatchState(state string) bool {
	switch strings.TrimSpace(state) {
	case generationdto.ProviderDispatchSending, generationdto.ProviderDispatchAccepted, generationdto.ProviderDispatchUnknown:
		return true
	default:
		return false
	}
}

func (svc Service) bindAcceptedProviderForLease(task *generationdto.Task, owner, providerRequestID string) error {
	if strings.TrimSpace(providerRequestID) == "" {
		return nil
	}
	if err := generationsvc.BindAcceptedProviderRequestForLease(svc.store, task.ID, owner, providerRequestID); err != nil {
		return err
	}
	task.ProviderRequestID = strings.TrimSpace(providerRequestID)
	task.ProviderDispatchState = generationdto.ProviderDispatchAccepted
	return nil
}

// reconcileUncertainProviderDispatch 处理已进入 sending/accepted/unknown 且缺失 provider_request_id 的领取任务：
//  1. 协议提供幂等回执查询时按原提交键查询：已受理 → 绑定真实上游任务号并继续回查；
//  2. 明确未受理 → 条件回退 pending 并换新提交键，返回 retry=true 允许本次按条件重试/后续切线；
//  3. 无法确认（无回执能力/查询失败/缺少提交键）→ 写 failed + unknown 终态并让账单转 uncertain，绝不重排重发。
func (svc Service) reconcileUncertainProviderDispatch(ctx context.Context, task *generationdto.Task, owner string, channel channelsdto.ChannelRuntime, exec generationsvc.TaskExecEnvelope, mode string, input channelsvc.Input) (bool, error) {
	if task == nil {
		return false, nil
	}
	store := svc.store
	key := strings.TrimSpace(task.ProviderSubmitKey)
	if key != "" {
		adapterCtx, adapter, handled, adapterErr := svc.declarativeAdapterForInput(store, ctx, channel, exec.ModelKey, input)
		if adapterErr == nil && handled && adapter != nil {
			if lookup, ok := generationsvc.ProtocolReceiptAdapter(adapter); ok {
				transport := generationsvc.ProtocolTransportFromInput(input)
				request := protocolRequestFromInput(input)
				if request.Extra == nil {
					request.Extra = map[string]any{}
				}
				request.Extra["idempotencyKey"] = key
				taskID, rejected, queryErr := svc.queryProtocolSubmissionReceipt(store, adapterCtx, transport, request, lookup, 0)
				if queryErr == nil && strings.TrimSpace(taskID) != "" {
					if bindErr := svc.bindAcceptedProviderForLease(task, owner, taskID); bindErr != nil {
						return false, bindErr
					}
					return false, svc.pollUnifiedTaskUpstream(ctx, task, owner, channel, exec, mode, input)
				}
				if queryErr == nil && rejected {
					newKey := uuid.NewString()
					if resetErr := generationrepository.NewStore(store).ResetProviderDispatchForRetry(task.ID, owner, key, newKey); resetErr != nil {
						return false, resetErr
					}
					task.ProviderDispatchState = generationdto.ProviderDispatchPending
					task.ProviderSubmitKey = newKey
					return true, nil
				}
			}
		}
	}
	if err := svc.failUnknownProviderDispatchTask(ctx, task, owner); err != nil {
		return false, err
	}
	return false, nil
}

// failUnknownProviderDispatchTask 把无法确认是否已受理的发送中任务收敛为 failed + dispatch=unknown，
// 证据为 unknown 并让 Finalize 将账单置 uncertain，绝不退款或重新提交上游。
func (svc Service) failUnknownProviderDispatchTask(ctx context.Context, task *generationdto.Task, owner string) error {
	if task == nil {
		return nil
	}
	task.ProviderDispatchState = generationdto.ProviderDispatchUnknown
	cause := errors.New("上游提交结果未知，已保留提交键等待人工核对")
	failErr := svc.failUnifiedTask(ctx, task, owner, cause)
	// failUnifiedTask 在终态提交成功后按契约返回原始 cause；以任务是否真正进入 failed 区分成功收敛与失租/基础设施失败。
	latest, readErr := generationrepository.NewStore(svc.store).GetTask(task.ID)
	if readErr != nil {
		return readErr
	}
	if latest != nil && latest.Status == taskstate.TaskStatusFailed {
		return nil
	}
	if failErr != nil {
		return failErr
	}
	return generationrepository.ErrTaskStateConflict
}
