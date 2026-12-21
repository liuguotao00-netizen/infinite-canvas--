package application

import (
	"log/slog"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	kernel "mfncanvas/internal/platform/kernel"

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
	store := svc.store
	taskIDs, err := workflowsrepository.NewStore(store).DeleteComfyBridge(svc.ClearBridgeConfig, id, scope, ownerID)
	if err != nil {
		return err
	}
	for _, taskID := range taskIDs {
		if taskID == "" {
			continue
		}
		if err := svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, "Bridge 设备已删除", true); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			slog.Warn(fmt.Sprintf("settle workflow task after deleting Comfy Bridge failed bridge=%s task=%s err=%v", id, taskID, err))
			continue
		}
		if _, err := workflowsrepository.NewStore(store).MarkComfyBridgeRequestCleanupReadyByTaskID(taskID); err != nil {
			slog.Warn(fmt.Sprintf("mark deleted Comfy Bridge request cleanup failed bridge=%s task=%s err=%v", id, taskID, err))
		}
	}
	svc.deps.Poller.Wake()
	return nil
}

func (svc Service) PollComfyBridge(ctx context.Context, bridge ComfyBridgeRef, queue string) (*workflowssvc.ComfyBridgeJob, error) {
	store := svc.store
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
	request, err := workflowsrepository.NewStore(store).ClaimComfyBridgeRequest(
		bridge.ID,
		queue,
		leaseToken,
		leaseExpiresAt,
	)
	if err != nil || request == nil {
		return nil, err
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
	taskIDs, hasActive, err := workflowsrepository.NewStore(store).ExpireComfyBridgeRequests(bridgeID)
	if err != nil {
		return false, err
	}
	for _, taskID := range taskIDs {
		if taskID == "" {
			continue
		}
		if err := svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, "Bridge 请求超时", true); err != nil {
			slog.Warn(fmt.Sprintf("settle expired Comfy Bridge task failed bridge=%s task=%s err=%v", bridgeID, taskID, err))
			continue
		}
		if _, err := workflowsrepository.NewStore(store).MarkComfyBridgeRequestCleanupReadyByTaskID(taskID); err != nil {
			slog.Warn(fmt.Sprintf("mark expired Comfy Bridge request cleanup failed bridge=%s task=%s err=%v", bridgeID, taskID, err))
		}
	}
	if len(taskIDs) > 0 {
		svc.deps.Poller.Wake()
	}
	return hasActive, nil
}

func (svc Service) CompleteComfyBridge(ctx context.Context, bridge ComfyBridgeRef, requestID, leaseToken, status string, result map[string]any, failure string) (bool, error) {
	store := svc.store
	if status != "succeeded" && status != "failed" {
		return false, errors.New("Bridge 结果状态无效")
	}
	requestID = strings.TrimSpace(requestID)
	leaseToken = strings.TrimSpace(leaseToken)
	if requestID == "" || leaseToken == "" {
		return false, errors.New("Bridge 请求租约无效")
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > 128<<20 {
		return false, errors.New("Bridge 结果过大或格式错误")
	}
	request, err := workflowsrepository.NewStore(store).GetComfyBridgeRequest(requestID)
	if err != nil {
		return false, err
	}
	if request.BridgeID != bridge.ID || request.OwnerScope != bridge.OwnerScope || request.OwnerID != bridge.OwnerID {
		return false, fmt.Errorf("%w：请求不存在或无权回传", workflowsdto.ErrComfyBridgeLeaseLost)
	}
	var urls []string
	if status == "succeeded" && request.Kind != "inspect_workflow" {
		urls, err = workflowResultURLs(string(encoded))
		if err != nil {
			status, failure = "failed", err.Error()
		}
	}
	accepted, err := workflowsrepository.NewStore(store).CompleteComfyBridgeRequest(
		requestID,
		bridge.ID,
		leaseToken,
		status,
		string(encoded),
		failure,
	)
	if err != nil || !accepted {
		return false, err
	}
	if request.TaskID == "" {
		return true, nil
	}
	if status == "succeeded" {
		if len(urls) == 0 {
			return false, errors.New("Bridge 成功结果缺少产物")
		}
		if err := svc.finishWorkflowTask(ctx, store, request.TaskID, "completed", urls, ""); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
	} else if err := svc.finishWorkflowTask(ctx, store, request.TaskID, "failed", nil, failure); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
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
		return false, errors.New("Bridge 清理确认参数无效")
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
	store := svc.store
	input.BridgeID = strings.TrimSpace(input.BridgeID)
	input.WorkflowID = strings.TrimSpace(input.WorkflowID)
	input.Capability = strings.TrimSpace(input.Capability)
	if input.BridgeID == "" || input.WorkflowID == "" {
		return workflowssvc.ComfyBridgeInspectResult{}, errors.New("Bridge 和工作流 ID 不能为空")
	}
	if input.Capability != "image" && input.Capability != "video" && input.Capability != "audio" {
		return workflowssvc.ComfyBridgeInspectResult{}, errors.New("工作流用途无效")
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
		if err := workflowsrepository.NewStore(store).DeleteComfyBridgeInspectRequest(request.ID); err != nil {
			slog.Warn(fmt.Sprintf("delete Comfy Bridge inspect request failed id=%s err=%v", request.ID, err))
		}
	}()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(workflows.InspectTimeout)
	defer timeout.Stop()
	for {
		current, err := workflowsrepository.NewStore(store).GetComfyBridgeRequest(request.ID)
		if err != nil {
			return workflowssvc.ComfyBridgeInspectResult{}, err
		}
		switch current.Status {
		case "succeeded":
			var result workflowssvc.ComfyBridgeInspectResult
			if err := json.Unmarshal([]byte(current.ResultJSON), &result); err != nil || len(result.WorkflowJSON) == 0 {
				return workflowssvc.ComfyBridgeInspectResult{}, errors.New("Bridge 返回的工作流检查结果无效")
			}
			return result, nil
		case "failed":
			return workflowssvc.ComfyBridgeInspectResult{}, errors.New(kernel.FirstNonBlankRaw(current.Error, "Bridge 检查工作流失败"))
		}
		select {
		case <-ctx.Done():
			return workflowssvc.ComfyBridgeInspectResult{}, ctx.Err()
		case <-timeout.C:
			return workflowssvc.ComfyBridgeInspectResult{}, errors.New("Bridge 检查工作流超时")
		case <-ticker.C:
		}
	}
}

func (svc Service) QueueComfyBridge(store *gorm.DB, scope, ownerID, bridgeID, taskID, kind string, payload map[string]any) (workflowsmodel.ComfyBridgeRequest, error) {
	bridge, err := workflowsrepository.NewStore(store).GetComfyBridge(bridgeID)
	if err != nil || !bridge.Enabled || bridge.OwnerScope != scope || bridge.OwnerID != ownerID {
		return workflowsmodel.ComfyBridgeRequest{}, errors.New("Bridge 不存在或无权使用")
	}
	if bridge.LastSeenAt == nil || time.Since(*bridge.LastSeenAt) >= 90*time.Second {
		return workflowsmodel.ComfyBridgeRequest{}, errors.New("Bridge 当前离线，请先启动本机程序")
	}
	encoded, err := json.Marshal(payload)
	if err != nil || len(encoded) > 96<<20 {
		return workflowsmodel.ComfyBridgeRequest{}, errors.New("Bridge 请求过大或格式错误")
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
