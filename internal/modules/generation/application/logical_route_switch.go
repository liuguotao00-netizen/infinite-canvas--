package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// canAttemptTaskChannelKeySwitch 判定运行中任务是否允许在确认未提交上游前执行同渠道内无感切换健康 API Key：
// 同时覆盖直连系统渠道任务与逻辑模型任务，零差价、零账单变更；已拿到上游任务号、非 pending 派发态、媒体恢复或视频样片升成片一律禁止切 Key。
func canAttemptTaskChannelKeySwitch(task *generationdto.Task) bool {
	if task == nil || task.Status != taskstate.TaskStatusRunning {
		return false
	}
	if strings.TrimSpace(task.ProviderRequestID) != "" || strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		return false
	}
	if isVideoDraftFinalizeTask(task) {
		return false
	}
	dispatchState := strings.TrimSpace(task.ProviderDispatchState)
	return dispatchState == "" || dispatchState == generationdto.ProviderDispatchPending
}

// canAttemptTaskRouteSwitch 仅允许确认未提交上游的标准逻辑模型任务同步切换备用线路（含免单逻辑模型任务）：
// 已取得上游任务号、提交状态未知/已受理、媒体恢复中、视频样片升成片或非运行租约任务一律不自动换线。
func canAttemptTaskRouteSwitch(task *generationdto.Task) bool {
	if !canAttemptTaskChannelKeySwitch(task) {
		return false
	}
	return strings.TrimSpace(task.LogicalModelID) != "" && strings.TrimSpace(task.RouteID) != ""
}

// isVideoDraftFinalizeTask 判断是否为视频样片升成片任务：
// 样片任务 ID 严格绑定原渠道，绝不允许跨渠道自动切换备用线路。
func isVideoDraftFinalizeTask(task *generationdto.Task) bool {
	if task == nil || strings.TrimSpace(task.InputJSON) == "" {
		return false
	}
	input := generationsvc.ParseTaskExecEnvelope(task.InputJSON).InputMap
	metadata, _ := input["metadata"].(map[string]any)
	return generationsvc.MetadataString(metadata, "videoDraftProviderTaskId") != "" ||
		generationsvc.MetadataString(metadata, "videoDraftSourceTaskId") != ""
}

// isFatalRouteSwitchError 判断是否为账号级/系统级致命错误（如账号停用、5xx、取消），遇到后必须立即终止探测。
func isFatalRouteSwitchError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, generationrepository.ErrTaskStateConflict) {
		return true
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		return appErr.Reason == kernel.ReasonAccountDisabled || appErr.Status >= 500
	}
	return false
}

// isSkippableCandidateRouteError 判断是否为单候选线路自身的缺价、超限、余额不足或业务冲突错误，允许继续探查其余候选线路。
func isSkippableCandidateRouteError(err error) bool {
	if err == nil || isFatalRouteSwitchError(err) {
		return false
	}
	if errors.Is(err, billingsvc.ErrModelPriceNotConfigured) {
		return true
	}
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr != nil
}

// recordTaskRouteUpstreamFailure 在任务遭遇上游明确 HTTP 失败（401/403/404/429）时写入分布式线路/渠道熔断：
// 逻辑模型任务与系统渠道直连任务（LogicalModelID == "" 但含真实渠道 ID / 模型标识）共用同一上报逻辑。
func (svc Service) recordTaskRouteUpstreamFailure(ctx context.Context, task *generationdto.Task, cause error) {
	if task == nil {
		return
	}
	exec := routeSwitchOriginalEnvelope(task)
	channelID := strings.TrimSpace(exec.ChannelID)
	channelModelID := kernel.FirstNonBlankRaw(strings.TrimSpace(task.ChannelModelID), strings.TrimSpace(exec.ChannelModelID))
	if channelModelID == "" && channelID != "" && strings.TrimSpace(exec.ModelKey) != "" && svc.deps.Channels.GetChannelModel != nil && svc.store != nil {
		if row, found, err := svc.deps.Channels.GetChannelModel(svc.store, channelID, strings.TrimSpace(exec.ModelKey)); err == nil && found {
			channelModelID = strings.TrimSpace(row.ID)
		}
	}
	if channelID == "" && channelModelID == "" {
		return
	}
	svc.recordRouteUpstreamFailureWithKey(ctx, channelID, channelModelID, strings.TrimSpace(task.ChannelKeyID), cause)
}

// recordRouteUpstreamFailure 提取上游 HTTP 状态码、错误正文与 Retry-After 并上报动态渠道熔断器（不含单 Key 维度）。
func (svc Service) recordRouteUpstreamFailure(ctx context.Context, channelID, channelModelID string, cause error) {
	svc.recordRouteUpstreamFailureWithKey(ctx, channelID, channelModelID, "", cause)
}

// recordRouteUpstreamFailureWithKey 提取上游 HTTP 状态码、错误正文、Retry-After 与本次命中的 Key ID 上报动态熔断器。
func (svc Service) recordRouteUpstreamFailureWithKey(ctx context.Context, channelID, channelModelID, channelKeyID string, cause error) {
	if cause == nil {
		return
	}
	if svc.deps.Channels.RecordRouteUpstreamFailureWithKey == nil && svc.deps.Channels.RecordRouteUpstreamFailure == nil {
		return
	}
	statusCode := 0
	errorText := cause.Error()
	var retryAfter time.Duration
	var httpErr generationsvc.ProtocolHTTPStatusError
	if errors.As(cause, &httpErr) {
		statusCode = httpErr.StatusCode
		if strings.TrimSpace(httpErr.Body) != "" {
			errorText = httpErr.Body + "\n" + errorText
		}
		retryAfter = httpErr.RetryAfter
	}
	if svc.deps.Channels.RecordRouteUpstreamFailureWithKey != nil {
		svc.deps.Channels.RecordRouteUpstreamFailureWithKey(ctx, strings.TrimSpace(channelID), strings.TrimSpace(channelModelID), strings.TrimSpace(channelKeyID), statusCode, errorText, retryAfter)
		return
	}
	svc.deps.Channels.RecordRouteUpstreamFailure(ctx, strings.TrimSpace(channelID), strings.TrimSpace(channelModelID), statusCode, errorText, retryAfter)
}

// trySwitchFailedTaskRoute 在任务确认未提交上游且原线路失败时同步自动切换下一候选可用线路：
//   - 事务外依次探测最多 4 条未试且未熔断的候选线路，不持有任何行锁；
//   - 开启唯一一次数据库事务，严格遵守全局锁序（活跃用户行 → 算力账户 → 任务 → 账单）依次尝试直切：
//   - unified 模式：锁定用户售价不变，仅更新供应商成本快照、路由/协议绑定与尝试；
//   - channel 模式：按原订单创建时间重算备用线路价格并在原 ChargeLimit/余额内原子补扣或退回预占差额；
//     超原 ChargeLimit、余额不足或轮次预算不足直接跳过该候选，若全部候选不可直切则终止切线并保留原失败退款，绝不进入暂停态；
//   - 免单任务（BillingOrderID == ""）跳过账单调整与账户锁，直接原地切换线路并记录失败尝试。
//
// 返回 handled=true 表示原任务已在当前租约下原地更新到新线路，调用方应立刻同步重试新线路。
func (svc Service) trySwitchFailedTaskRoute(ctx context.Context, task *generationdto.Task, owner string, cause error) (bool, error) {
	if !canAttemptTaskRouteSwitch(task) {
		return false, nil
	}
	if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		return false, nil
	}
	if svc.deps.Channels.ResolveLogicalModelSelectionExcluding == nil {
		return false, nil
	}
	hasBilling := strings.TrimSpace(task.BillingOrderID) != ""
	if hasBilling && svc.deps.Billing.ApplyRouteSwitch == nil {
		return false, nil
	}
	store := svc.store
	attempted, err := generationrepository.NewStore(store).RouteAttemptRouteIDs(task.ID, task.RouteRun)
	if err != nil {
		return false, err
	}
	exclude := map[string]bool{strings.TrimSpace(task.RouteID): true}
	for _, id := range attempted {
		exclude[id] = true
	}
	previousEnv := routeSwitchOriginalEnvelope(task)
	previousChannelID := previousEnv.ChannelID

	// 事务外探测候选线路并构造执行入参（最多收集 4 条有效候选），不持有任何行锁；
	// 因余额不足、超限、缺价等在事务内被跳过的候选会写入本次排除集，绝不重复选中消耗 maxRouteSwitchAttempts。
	skippedInTx := make(map[string]bool)
	var lastBusinessErr error
	maxAttempts := svc.maxFailoverAttempts()
	for round := 0; round < maxAttempts; round++ {
		candidates := make([]*routeSwitchCandidate, 0, maxAttempts)
		exhausted := false
		for len(candidates) < maxAttempts {
			excludeRouteIDs := make([]string, 0, len(exclude))
			for id := range exclude {
				if id != "" {
					excludeRouteIDs = append(excludeRouteIDs, id)
				}
			}
			inputCopy := cloneTaskInputMap(previousEnv.InputMap)
			resolvedInput, routed, resolveErr := svc.deps.Channels.ResolveLogicalModelSelectionExcluding(
				store, Actor{ID: task.UserID}, task.LogicalModelID, inputCopy, task.Type, task.Operation, excludeRouteIDs)
			if resolveErr != nil {
				if isFatalRouteSwitchError(resolveErr) {
					return false, resolveErr
				}
				exhausted = true
				break
			}
			if routed == nil || strings.TrimSpace(routed.Route.ID) == "" {
				exhausted = true
				break
			}
			candidateRouteID := strings.TrimSpace(routed.Route.ID)
			if exclude[candidateRouteID] {
				exhausted = true
				break
			}
			exclude[candidateRouteID] = true
			candidate, buildErr := svc.buildRouteSwitchCandidate(store, task, resolvedInput, routed)
			if buildErr != nil {
				if isFatalRouteSwitchError(buildErr) {
					return false, buildErr
				}
				var appErr *kernel.AppError
				if errors.As(buildErr, &appErr) {
					lastBusinessErr = appErr
				}
				continue
			}
			candidates = append(candidates, candidate)
		}
		if len(candidates) == 0 {
			break
		}

		var switched *generationdto.Task
		txErr := store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// 单次事务严格遵守全局锁序：活跃用户行 → 算力账户（如有账单）→ 任务 → 账单。
			if activeErr := svc.ensureActiveUserTx(ctx, tx, task.UserID); activeErr != nil {
				return activeErr
			}
			if hasBilling {
				if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
					return lockErr
				}
			}
			locked, lockErr := generationrepository.NewStore(tx).LockTaskForRouteSwitchInTx(tx, task.ID, owner, task.RouteID)
			if lockErr != nil {
				return lockErr
			}

			for _, candidate := range candidates {
				if skippedInTx[candidate.routeID] {
					continue
				}
				if hasBilling {
					switchReq := candidate.request
					switchReq.BeforeAdjust = func(holdDelta int64) error {
						return svc.validateRouteSwitchTurnBudget(tx, locked, holdDelta)
					}
					if _, billErr := svc.deps.Billing.ApplyRouteSwitch(tx, switchReq); billErr != nil {
						if isSkippableCandidateRouteError(billErr) {
							skippedInTx[candidate.routeID] = true
							exclude[candidate.routeID] = true
							lastBusinessErr = billErr
							continue
						}
						return billErr
					}
				} else if budgetErr := svc.validateRouteSwitchTurnBudget(tx, locked, 0); budgetErr != nil {
					if isSkippableCandidateRouteError(budgetErr) {
						skippedInTx[candidate.routeID] = true
						exclude[candidate.routeID] = true
						lastBusinessErr = budgetErr
						continue
					}
					return budgetErr
				}

				attempt := &generationmodel.RouteAttempt{
					RouteID: locked.RouteID, ChannelModelID: locked.ChannelModelID, ChannelID: previousChannelID,
					ChannelKeyID: strings.TrimSpace(locked.ChannelKeyID),
					Status:       "failed", DispatchState: "rejected_no_job", ProtocolBindingJSON: locked.ProtocolBindingJSON,
					FailureCode: routeSwitchFailureCode(cause), FailureMessage: kernel.TruncateRunes(strings.TrimSpace(causeText(cause)), 1000),
				}
				updated, switchErr := generationrepository.NewStore(tx).SwitchTaskRouteInTx(tx, task.ID, generationrepository.TaskRouteSwitch{
					Owner: owner, ExpectedRouteID: task.RouteID, RouteID: candidate.routeID,
					LogicalModelRevisionID: candidate.logicalModelRevisionID,
					ChannelModelID:         candidate.channelModelID, InputJSON: candidate.inputJSON,
					ProtocolBindingJSON: candidate.protocolBinding, SubmitKey: uuid.NewString(), Attempt: attempt,
				})
				if switchErr != nil {
					return switchErr
				}
				switched = updated
				return nil
			}
			return nil
		})
		if txErr != nil {
			if errors.Is(txErr, generationrepository.ErrTaskStateConflict) {
				return false, nil
			}
			return false, txErr
		}
		if switched != nil {
			*task = *switched
			return true, nil
		}
		if exhausted {
			break
		}
	}
	if lastBusinessErr != nil {
		return false, lastBusinessErr
	}
	return false, nil
}

func routeSwitchFailureCode(cause error) string {
	var httpErr generationsvc.ProtocolHTTPStatusError
	if errors.As(cause, &httpErr) && httpErr.StatusCode > 0 {
		return fmt.Sprintf("upstream_%d", httpErr.StatusCode)
	}
	var appErr *kernel.AppError
	if errors.As(cause, &appErr) && appErr != nil && strings.TrimSpace(string(appErr.Reason)) != "" {
		return string(appErr.Reason)
	}
	return "task_failed"
}

// cloneTaskInputMap 深拷贝已解析的任务输入字典，避免候选线路解析修改共享 map 结构。
func cloneTaskInputMap(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = cloneTaskInputValue(v)
	}
	return out
}

func cloneTaskInputValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return cloneTaskInputMap(typed)
	case []any:
		cp := make([]any, len(typed))
		for i, elem := range typed {
			cp[i] = cloneTaskInputValue(elem)
		}
		return cp
	default:
		return v
	}
}
