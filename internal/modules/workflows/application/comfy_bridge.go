package application

import (
	"log/slog"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	workflowssvc "mfncanvas/internal/modules/workflows/service"

	"mfncanvas/internal/modules/workflows"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (svc Service) DeleteComfyBridge(ctx context.Context, scope, ownerID, id string) error {
	store := svc.store.WithContext(ctx)
	repo := workflowsrepository.NewStore(store).WithContext(ctx)
	var clearSystemConfig func(*gorm.DB, string) error
	if scope == "system" {
		clearSystemConfig = svc.ClearSystemBridgeConfig
	}
	taskIDs, err := repo.DeleteComfyBridge(clearSystemConfig, id, scope, ownerID)
	if err != nil {
		return err
	}
	for _, taskID := range taskIDs {
		if taskID == "" {
			continue
		}
		if err := svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, "Bridge 设备已删除", failureReview); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.Warn(fmt.Sprintf("settle workflow task after deleting Comfy Bridge failed bridge=%s task=%s err=%v", id, taskID, err))
			continue
		}
		if _, err := repo.MarkComfyBridgeRequestCleanupReadyByTaskID(taskID); err != nil {
			slog.Warn(fmt.Sprintf("mark deleted Comfy Bridge request cleanup failed bridge=%s task=%s err=%v", id, taskID, err))
		}
	}
	svc.deps.Poller.Wake()
	return nil
}

func (svc Service) PollComfyBridge(ctx context.Context, bridge ComfyBridgeRef, queue string) (*workflowssvc.ComfyBridgeJob, error) {
	store := svc.store.WithContext(ctx)
	if queue != "inspect" {
		queue = "execute"
	}
	if queue == "execute" {
		if _, err := svc.ExpireComfyBridgeRequests(ctx, store, bridge.ID); err != nil {
			return nil, err
		}
	}
	leaseToken := uuid.NewString()
	leaseExpiresAt := time.Now().Add(workflowssvc.ComfyBridgeLeaseDuration)
	request, err := workflowsrepository.NewStore(store).WithContext(ctx).ClaimComfyBridgeRequest(
		bridge.ID,
		queue,
		leaseToken,
		leaseExpiresAt,
	)
	if err != nil || request == nil {
		return nil, err
	}
	// ComfyUI 任务在 Bridge 真正认领准备发往本机前才 CAS 写 sending：
	// 排队期间用户取消则拒绝派发并标记 Bridge 请求为 rejected，避免排队取消误落 uncertain。
	if queue != "inspect" && strings.TrimSpace(request.TaskID) != "" {
		record, recErr := generationsvc.GetWorkflowTaskRecordByID(store, request.TaskID)
		if recErr != nil {
			return nil, recErr
		}
		if record != nil {
			dispatch := strings.TrimSpace(record.ProviderDispatchState)
			if dispatch == "" || dispatch == taskstate.DispatchPending {
				submitKey := strings.TrimSpace(record.ProviderSubmitKey)
				if submitKey == "" {
					submitKey = strings.TrimSpace(request.TaskID)
				}
				if err := generationsvc.BeginWorkflowProviderDispatch(store, request.TaskID, submitKey); err != nil {
					if generationsvc.IsWorkflowTaskStateConflict(err) {
						_, _ = workflowsrepository.NewStore(store).WithContext(ctx).CompleteComfyBridgeRequest(
							request.ID, bridge.ID, leaseToken, "failed", "{}", "任务已取消或状态已变化", "rejected",
						)
						return nil, nil
					}
					return nil, err
				}
			}
		}
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(request.PayloadJSON), &payload); err != nil {
		return nil, err
	}
	var checkpoint map[string]any
	if request.CheckpointJSON != "" {
		if err := json.Unmarshal([]byte(request.CheckpointJSON), &checkpoint); err != nil {
			return nil, err
		}
	}
	return &workflowssvc.ComfyBridgeJob{
		ID:             request.ID,
		Kind:           request.Kind,
		TaskID:         request.TaskID,
		BridgeID:       bridge.ID,
		Payload:        payload,
		Checkpoint:     checkpoint,
		LeaseToken:     leaseToken,
		LeaseExpiresAt: leaseExpiresAt,
		CreatedAt:      request.CreatedAt,
	}, nil
}

func (svc Service) ExpireComfyBridgeRequests(ctx context.Context, store *gorm.DB, bridgeID string) (bool, error) {
	repo := workflowsrepository.NewStore(store).WithContext(ctx)
	taskIDs, hasActive, err := repo.ExpireComfyBridgeRequests(bridgeID)
	if err != nil {
		return false, err
	}
	for _, taskID := range taskIDs {
		if taskID == "" {
			continue
		}
		kind := failureReview
		if expiredReq, found, lookupErr := repo.GetComfyBridgeRequestByTaskID(taskID); lookupErr == nil && found &&
			(workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(expiredReq.CheckpointJSON) || workflowsrepository.ComfyBridgeCheckpointSubmitted(expiredReq.CheckpointJSON)) {
			// 已拿到 promptID 或已持久写入 dispatch=unknown 的超时请求，必须同步写 tasks.provider_dispatch_state=unknown + 账单 uncertain。
			kind = failureUnknownSubmission
		}
		if err := svc.finishWorkflowTaskWithReview(ctx, store.WithContext(ctx), taskID, "failed", nil, "Bridge 请求超时", kind); err != nil {
			slog.Warn(fmt.Sprintf("settle expired Comfy Bridge task failed bridge=%s task=%s err=%v", bridgeID, taskID, err))
			continue
		}
		if _, err := repo.MarkComfyBridgeRequestCleanupReadyByTaskID(taskID); err != nil {
			slog.Warn(fmt.Sprintf("mark expired Comfy Bridge request cleanup failed bridge=%s task=%s err=%v", bridgeID, taskID, err))
		}
	}
	if len(taskIDs) > 0 {
		svc.deps.Poller.Wake()
	}
	return hasActive, nil
}

// CompleteComfyBridge 收敛 Bridge 回传结果：
//   - succeeded：正常交付并结算（结果无法解析转待核对）；
//   - failed + dispatch=unknown（或旧检查点停在 submitting/submitted 且缺明确标记）：Bridge 在提交/执行期间中断
//     且无法确认，任务 failed + provider_dispatch_state=unknown、证据 unknown、账单 uncertain，
//     绝不自动退款或换键重发；
//   - failed + dispatch=rejected/pending：上游明确业务拒绝，确认未受理，任务 failed + dispatch=pending，可安全退款；
//   - failed + dispatch=upstream_failed：上游明确执行失败，按 failureConfirmed 收敛（非 unknown、非 resultUnparsable）；
//   - failed + dispatch=result_persistence_failed：上游已成功但结果保存/解析/回传超限失败，
//     置 resultUnparsable=true 并落库 resultPersistenceFailed + upstreamSucceeded 证据，账单 uncertain 绝不静默退款。
func (svc Service) CompleteComfyBridge(ctx context.Context, bridge ComfyBridgeRef, requestID, leaseToken, status string, result map[string]any, failure string, dispatchStates ...string) (bool, error) {
	store := svc.store.WithContext(ctx)
	repo := workflowsrepository.NewStore(store).WithContext(ctx)
	if status != "succeeded" && status != "failed" {
		return false, kernel.BadRequest("Bridge 结果状态无效")
	}
	requestedDispatch := ""
	if len(dispatchStates) > 0 {
		requestedDispatch = strings.TrimSpace(dispatchStates[0])
	}
	switch requestedDispatch {
	case "", taskstate.DispatchUnknown, taskstate.DispatchPending, "rejected",
		workflowsrepository.ComfyBridgeDispatchUpstreamFailed,
		workflowsrepository.ComfyBridgeDispatchResultPersistenceFailed:
	default:
		return false, kernel.BadRequest("Bridge 提交状态无效")
	}
	if status == "succeeded" && requestedDispatch != "" {
		return false, kernel.BadRequest("Bridge 提交状态无效")
	}
	requestID = strings.TrimSpace(requestID)
	leaseToken = strings.TrimSpace(leaseToken)
	if requestID == "" || leaseToken == "" {
		return false, kernel.BadRequest("Bridge 请求租约无效")
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > 128<<20 {
		return false, kernel.BadRequest("Bridge 结果过大或格式错误")
	}
	request, err := repo.GetComfyBridgeRequest(requestID)
	if err != nil {
		return false, err
	}
	if request.BridgeID != bridge.ID || request.OwnerScope != bridge.OwnerScope || request.OwnerID != bridge.OwnerID {
		return false, fmt.Errorf("%w：请求不存在或无权回传", workflowsdto.ErrComfyBridgeLeaseLost)
	}
	// 按统一新契约分类：显式 upstream_failed/result_persistence_failed 走对应分支；
	// 已拿到 promptID 时绝不允许按 rejected/pending/空标记静默退款，一律收敛为 unknown（账单 uncertain）；
	// 任务已进入 sending/unknown/accepted 时，收到空 dispatchState 同样一律收敛为 unknown（账单 uncertain）。
	dispatchMarker := ""
	resultUnparsable := false
	if status == "failed" {
		dispatchMarker = requestedDispatch
		submitted := workflowsrepository.ComfyBridgeCheckpointSubmitted(request.CheckpointJSON)
		if dispatchMarker == workflowsrepository.ComfyBridgeDispatchResultPersistenceFailed {
			resultUnparsable = true
		} else if submitted && dispatchMarker != workflowsrepository.ComfyBridgeDispatchUpstreamFailed {
			dispatchMarker = taskstate.DispatchUnknown
		} else if dispatchMarker == "" {
			if workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(request.CheckpointJSON) {
				dispatchMarker = taskstate.DispatchUnknown
			} else if strings.TrimSpace(request.TaskID) != "" {
				if taskRec, recErr := generationsvc.GetWorkflowTaskRecordByID(store, request.TaskID); recErr != nil {
					return false, recErr
				} else if taskRec != nil {
					ds := strings.TrimSpace(taskRec.ProviderDispatchState)
					if ds == taskstate.DispatchSending || ds == taskstate.DispatchUnknown || ds == taskstate.DispatchAccepted {
						dispatchMarker = taskstate.DispatchUnknown
					}
				}
			}
		}
	}
	dispatchUnknown := dispatchMarker == taskstate.DispatchUnknown
	var urls []string
	// resultUnparsable 表示 Bridge 回传 succeeded 但产物无法解析，或 Bridge 产物超限/格式无效：
	// 上游已执行成功，必须持久写入 result_persistence_failed 标记，绝不按普通失败退款。
	if status == "succeeded" && request.Kind != "inspect_workflow" {
		urls, err = workflowResultURLs(string(encoded))
		if err != nil {
			status, failure, resultUnparsable = "failed", err.Error(), true
			dispatchMarker = workflowsrepository.ComfyBridgeDispatchResultPersistenceFailed
			dispatchUnknown = false
		}
	}
	accepted, err := repo.CompleteComfyBridgeRequest(
		requestID,
		bridge.ID,
		leaseToken,
		status,
		string(encoded),
		failure,
		dispatchMarker,
	)
	if err != nil || !accepted {
		return false, err
	}
	if request.TaskID == "" {
		return true, nil
	}
	var finishErr error
	switch {
	case status == "succeeded":
		if len(urls) == 0 {
			return false, kernel.BadRequest("Bridge 成功结果缺少产物")
		}
		finishErr = svc.finishWorkflowTask(ctx, store, request.TaskID, "completed", urls, "")
	case resultUnparsable:
		msg := strings.TrimSpace(failure)
		if msg == "" {
			msg = "上游已成功但结果无法解析或保存失败"
		} else if !strings.HasPrefix(msg, "上游已成功") {
			msg = "上游已成功但结果无法解析：" + msg
		}
		finishErr = svc.finishWorkflowTaskWithReview(ctx, store, request.TaskID, "failed", nil, msg, failureResultPersistence)
	case dispatchUnknown:
		if strings.TrimSpace(failure) == "" {
			failure = "Bridge 提交 ComfyUI 任务期间中断，提交结果未知，费用待核对"
		}
		finishErr = svc.finishWorkflowTaskWithReview(ctx, store, request.TaskID, "failed", nil, failure, failureUnknownSubmission)
	case dispatchMarker == "rejected" || dispatchMarker == taskstate.DispatchPending:
		finishErr = svc.finishWorkflowTaskWithReview(ctx, store, request.TaskID, "failed", nil, failure, failureRejected)
	case dispatchMarker == workflowsrepository.ComfyBridgeDispatchUpstreamFailed:
		finishErr = svc.finishWorkflowTaskWithReview(ctx, store, request.TaskID, "failed", nil, failure, failureConfirmed)
	default:
		finishErr = svc.finishWorkflowTaskWithReview(ctx, store, request.TaskID, "failed", nil, failure, failureDerived)
	}
	if finishErr != nil && !errors.Is(finishErr, gorm.ErrRecordNotFound) {
		return false, finishErr
	}
	return true, nil
}

func (svc Service) ConfirmComfyBridgeResultCleanup(
	bridge ComfyBridgeRef,
	requestID, leaseToken string,
) (bool, error) {
	store := svc.store
	requestID = strings.TrimSpace(requestID)
	leaseToken = strings.TrimSpace(leaseToken)
	if requestID == "" || leaseToken == "" {
		return false, kernel.BadRequest("Bridge 清理确认参数无效")
	}
	confirmed, err := workflowsrepository.NewStore(store).ConfirmComfyBridgeRequestCleanup(
		requestID,
		bridge.ID,
		leaseToken,
	)
	if err == nil && confirmed {
		svc.deps.Poller.Wake()
	}
	return confirmed, err
}

func (svc Service) InspectComfyBridge(ctx context.Context, scope, ownerID string, input workflowssvc.ComfyBridgeInspectInput) (workflowssvc.ComfyBridgeInspectResult, error) {
	store := svc.store.WithContext(ctx)
	repo := workflowsrepository.NewStore(store).WithContext(ctx)
	input.BridgeID = strings.TrimSpace(input.BridgeID)
	input.WorkflowID = strings.TrimSpace(input.WorkflowID)
	input.Capability = strings.TrimSpace(input.Capability)
	if input.BridgeID == "" || input.WorkflowID == "" {
		return workflowssvc.ComfyBridgeInspectResult{}, kernel.BadRequest("Bridge 和工作流 ID 不能为空")
	}
	if input.Capability != "image" && input.Capability != "video" && input.Capability != "audio" {
		return workflowssvc.ComfyBridgeInspectResult{}, kernel.BadRequest("工作流用途无效")
	}
	payload := map[string]any{"workflowId": input.WorkflowID, "capability": input.Capability}
	if len(input.WorkflowJSON) > 0 {
		payload["workflowJson"] = input.WorkflowJSON
	}
	request, err := svc.QueueComfyBridge(store, scope, ownerID, input.BridgeID, "", "inspect_workflow", payload)
	if err != nil {
		return workflowssvc.ComfyBridgeInspectResult{}, err
	}
	defer func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cleanCancel()
		if err := workflowsrepository.NewStore(svc.store).WithContext(cleanCtx).DeleteComfyBridgeInspectRequest(request.ID); err != nil {
			slog.Warn(fmt.Sprintf("delete Comfy Bridge inspect request failed id=%s err=%v", request.ID, err))
		}
	}()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(workflows.InspectTimeout)
	defer timeout.Stop()
	for {
		current, err := repo.GetComfyBridgeRequest(request.ID)
		if err != nil {
			return workflowssvc.ComfyBridgeInspectResult{}, err
		}
		switch current.Status {
		case "succeeded":
			var result workflowssvc.ComfyBridgeInspectResult
			if err := json.Unmarshal([]byte(current.ResultJSON), &result); err != nil || len(result.WorkflowJSON) == 0 {
				return workflowssvc.ComfyBridgeInspectResult{}, kernel.NewBusinessError(kernel.ReasonBadGateway, "Bridge 返回的工作流检查结果无效")
			}
			return result, nil
		case "failed":
			return workflowssvc.ComfyBridgeInspectResult{}, kernel.NewBusinessError(kernel.ReasonBadGateway, kernel.FirstNonBlankRaw(current.Error, "Bridge 检查工作流失败"))
		}
		select {
		case <-ctx.Done():
			return workflowssvc.ComfyBridgeInspectResult{}, ctx.Err()
		case <-timeout.C:
			return workflowssvc.ComfyBridgeInspectResult{}, kernel.NewBusinessError(kernel.ReasonTimeout, "Bridge 检查工作流超时")
		case <-ticker.C:
		}
	}
}

func (svc Service) QueueComfyBridge(store *gorm.DB, scope, ownerID, bridgeID, taskID, kind string, payload map[string]any) (workflowsmodel.ComfyBridgeRequest, error) {
	bridge, err := workflowsrepository.NewStore(store).GetComfyBridge(bridgeID)
	if err != nil || !bridge.Enabled || bridge.OwnerScope != scope || bridge.OwnerID != ownerID {
		return workflowsmodel.ComfyBridgeRequest{}, kernel.Forbidden("Bridge 不存在或无权使用")
	}
	if bridge.LastSeenAt == nil || time.Since(*bridge.LastSeenAt) >= 90*time.Second {
		return workflowsmodel.ComfyBridgeRequest{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "Bridge 当前离线，请先启动本机程序")
	}
	encoded, err := json.Marshal(payload)
	if err != nil || len(encoded) > 96<<20 {
		return workflowsmodel.ComfyBridgeRequest{}, kernel.BadRequest("Bridge 请求过大或格式错误")
	}
	now := time.Now()
	expiresAt := now.Add(workflowssvc.WorkflowTaskTimeout)
	if kind == "inspect_workflow" {
		expiresAt = now.Add(workflows.InspectTimeout)
	}
	request := workflowsmodel.ComfyBridgeRequest{ID: uuid.NewString(), BridgeID: bridgeID, OwnerScope: scope, OwnerID: ownerID, TaskID: taskID, Kind: kind, Status: "pending", PayloadJSON: string(encoded), ExpiresAt: expiresAt, CreatedAt: now, UpdatedAt: now}
	if err := workflowsrepository.NewStore(store).SaveComfyBridgeRequest(request, generationsvc.LockTaskStatus); err != nil {
		return workflowsmodel.ComfyBridgeRequest{}, err
	}
	svc.deps.Poller.Wake()
	return request, nil
}
