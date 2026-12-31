package application

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// QueryBillingTask 只读查询工作流/草稿任务：Comfy 读已落库请求行，RunningHub 轮询上游，不改任务或账单。
func (svc Service) QueryBillingTask(ctx context.Context, req generationsvc.TaskQueryRequest) (generationsvc.TaskQueryResult, error) {
	ctx = kernel.EnsureContext(ctx)
	record, err := generationsvc.GetWorkflowTaskRecordByID(svc.store, strings.TrimSpace(req.TaskID))
	if err != nil {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, Message: "读取任务失败"}, nil
	}
	if record == nil {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, Message: "任务不存在"}, nil
	}
	if strings.TrimSpace(req.UserID) != "" && record.UserID != strings.TrimSpace(req.UserID) {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnauthorized, Message: "无权查询该任务"}, nil
	}
	kind := strings.TrimSpace(req.ExecutionKind)
	if kind == "" {
		kind = strings.TrimSpace(record.ExecutionKind)
	}
	if kind == generationdto.ExecutionKindAgentDraft {
		return queryDraftBillingTask(record), nil
	}
	if kind != "" && kind != generationdto.ExecutionKindWorkflow {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnsupported, Message: "当前任务不是工作流执行器"}, nil
	}
	return svc.queryWorkflowBillingTask(ctx, record, req)
}

func queryDraftBillingTask(record *generationsvc.WorkflowTaskRecord) generationsvc.TaskQueryResult {
	if record != nil && generationsvc.TaskStatusTerminal(record.Status) && strings.TrimSpace(record.SettlementEvidenceJSON) != "" {
		return persistedWorkflowQueryResult(record)
	}
	return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnsupported, Message: "草稿任务不支持只读查单"}
}

func (svc Service) queryWorkflowBillingTask(ctx context.Context, record *generationsvc.WorkflowTaskRecord, req generationsvc.TaskQueryRequest) (generationsvc.TaskQueryResult, error) {
	providerID := generationsvc.RealProviderRequestID(record.ID, kernel.FirstNonBlankRaw(req.ProviderRequestID, record.ProviderRequestID))
	if generationsvc.TaskStatusTerminal(record.Status) && strings.TrimSpace(record.SettlementEvidenceJSON) != "" {
		return persistedWorkflowQueryResult(record), nil
	}
	bridge, hasBridge, err := workflowsrepository.NewStore(svc.store).GetComfyBridgeRequestByTaskID(record.ID)
	if err != nil {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, Message: "读取 Bridge 请求失败"}, nil
	}
	if hasBridge {
		resultPersistFailed := workflowsrepository.ComfyBridgeCheckpointResultPersistenceFailed(bridge.CheckpointJSON)
		explicitUpstreamFailed := workflowsrepository.ComfyBridgeCheckpointUpstreamFailed(bridge.CheckpointJSON)
		explicitRejected := workflowsrepository.ComfyBridgeCheckpointRejected(bridge.CheckpointJSON)
		taskSendingOrSubmitted := record.ProviderDispatchState == taskstate.DispatchSending ||
			record.ProviderDispatchState == taskstate.DispatchUnknown ||
			record.ProviderDispatchState == taskstate.DispatchAccepted ||
			bridge.ClaimedAt != nil
		dispatchUnknown := workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(bridge.CheckpointJSON) ||
			(!resultPersistFailed && workflowsrepository.ComfyBridgeCheckpointSubmitted(bridge.CheckpointJSON) && !explicitUpstreamFailed) ||
			(!resultPersistFailed && !explicitUpstreamFailed && !explicitRejected && taskSendingOrSubmitted)
		return queryComfyBridgeBillingTask(
			record,
			providerID,
			bridge.Status,
			bridge.ResultJSON,
			bridge.Error,
			dispatchUnknown,
			resultPersistFailed,
		), nil
	}
	if generationsvc.TaskStatusTerminal(record.Status) {
		return persistedWorkflowQueryResult(record), nil
	}
	if providerID == "" {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryPending, Message: "工作流任务尚未绑定真实上游请求号"}, nil
	}
	channel, found, loadErr := svc.workflowQueryChannel(ctx, record)
	if loadErr != nil {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, ProviderRequestID: providerID, Message: "读取渠道失败"}, nil
	}
	if !found {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, ProviderRequestID: providerID, Message: "工作流渠道不可用"}, nil
	}
	if strings.TrimSpace(channel.APIKey) == "" {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnauthorized, ProviderRequestID: providerID, Message: "无权查询上游任务"}, nil
	}
	capture := &LogEntry{}
	urls, done, pollErr := svc.PollRunningHubTask(ctx, channel, providerID, capture)
	if capture.StatusCode == http.StatusUnauthorized || capture.StatusCode == http.StatusForbidden {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnauthorized, ProviderRequestID: providerID, Message: "无权查询上游任务"}, nil
	}
	if pollErr != nil {
		if errors.Is(pollErr, workflowssvc.ErrRunningHubResultUncertain) {
			evidence := workflowQueryEvidence(record, providerID)
			evidence.UpstreamSucceeded = true
			evidence.ResultPersistenceFailed = true
			evidence.UpstreamFailed = false
			evidence.ProviderSubmitted = false
			evidence.SubmissionOutcome = "unknown"
			evidence.Summary = pollErr.Error()
			evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
			return generationsvc.TaskQueryResult{
				Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusFailed),
				ProviderRequestID: providerID, Evidence: evidence,
			}, nil
		}
		if errors.Is(pollErr, workflowssvc.ErrRunningHubTaskTerminal) {
			evidence := workflowQueryEvidence(record, providerID)
			evidence.UpstreamFailed = true
			evidence.ProviderSubmitted = true
			evidence.SubmissionOutcome = "accepted"
			evidence.Summary = pollErr.Error()
			evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
			return generationsvc.TaskQueryResult{
				Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusFailed),
				ProviderRequestID: providerID, Evidence: evidence,
			}, nil
		}
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, ProviderRequestID: providerID, Message: "任务查单失败"}, nil
	}
	if !done {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryPending, ProviderRequestID: providerID, Message: "上游任务状态未决"}, nil
	}
	evidence := workflowQueryEvidence(record, providerID)
	evidence.UpstreamSucceeded = true
	evidence.ProviderSubmitted = true
	evidence.SubmissionOutcome = "accepted"
	evidence.Delivered = strings.TrimSpace(record.ResultJSON) != "" && len(urls) > 0
	evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	return generationsvc.TaskQueryResult{
		Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusSucceeded),
		ProviderRequestID: providerID, Evidence: evidence,
	}, nil
}

func queryComfyBridgeBillingTask(record *generationsvc.WorkflowTaskRecord, providerID, status, resultJSON, bridgeError string, dispatchUnknown, resultPersistenceFailed bool) generationsvc.TaskQueryResult {
	switch strings.TrimSpace(status) {
	case "pending", "claimed":
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryPending, ProviderRequestID: providerID, Message: "Bridge 任务尚未完成"}
	case "failed":
		evidence := workflowQueryEvidence(record, providerID)
		evidence.Summary = strings.TrimSpace(bridgeError)
		evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
		if resultPersistenceFailed {
			evidence.UpstreamSucceeded = true
			evidence.ResultPersistenceFailed = true
			evidence.ProviderSubmitted = true
			evidence.SubmissionOutcome = "accepted"
			return generationsvc.TaskQueryResult{
				Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusFailed),
				ProviderRequestID: providerID, Evidence: evidence,
			}
		}
		if dispatchUnknown {
			// 提交/执行 ComfyUI 结果未知：查单只能证明结果未知，不得伪装成“已受理且上游失败”退款。
			evidence.SubmissionOutcome = "unknown"
			evidence.UpstreamFailed = false
			evidence.ProviderSubmitted = false
			return generationsvc.TaskQueryResult{
				Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusFailed),
				ProviderRequestID: providerID, Evidence: evidence,
			}
		}
		evidence.UpstreamFailed = true
		evidence.ProviderSubmitted = true
		evidence.SubmissionOutcome = "accepted"
		return generationsvc.TaskQueryResult{
			Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusFailed),
			ProviderRequestID: providerID, Evidence: evidence,
		}
	case "succeeded":
		if _, err := decodeWorkflowResultMediaURLs(resultJSON); err != nil {
			evidence := workflowQueryEvidence(record, providerID)
			evidence.UpstreamSucceeded = true
			evidence.ResultPersistenceFailed = true
			evidence.ProviderSubmitted = true
			evidence.SubmissionOutcome = "accepted"
			evidence.Summary = "上游已成功但结果无法解析"
			evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
			return generationsvc.TaskQueryResult{
				Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusFailed),
				ProviderRequestID: providerID, Evidence: evidence,
			}
		}
		evidence := workflowQueryEvidence(record, providerID)
		evidence.UpstreamSucceeded = true
		evidence.ProviderSubmitted = true
		evidence.SubmissionOutcome = "accepted"
		evidence.Delivered = record != nil && strings.TrimSpace(record.ResultJSON) != ""
		evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
		return generationsvc.TaskQueryResult{
			Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusSucceeded),
			ProviderRequestID: providerID, Evidence: evidence,
		}
	default:
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryPending, ProviderRequestID: providerID, Message: "Bridge 任务状态未决"}
	}
}

func (svc Service) workflowQueryChannel(ctx context.Context, record *generationsvc.WorkflowTaskRecord) (channelsdto.ChannelRuntime, bool, error) {
	if record == nil {
		return channelsdto.ChannelRuntime{}, false, nil
	}
	channelID := ""
	channelKeyID := ""
	if plan, err := decodeWorkflowPlan(record.WorkflowPlanJSON); err == nil {
		channelID = strings.TrimSpace(plan.ChannelID)
		channelKeyID = strings.TrimSpace(plan.ChannelKeyID)
	}
	if channelID == "" {
		exec := generationsvc.ParseTaskExecEnvelope(record.InputJSON)
		channelID = strings.TrimSpace(exec.ChannelID)
	}
	if svc.store != nil && strings.TrimSpace(record.UserID) != "" && strings.TrimSpace(record.ID) != "" {
		if fullTask, ok, err := generationsvc.GetTaskForUser(svc.store, record.UserID, record.ID); err == nil && ok && fullTask != nil && strings.TrimSpace(fullTask.ChannelKeyID) != "" {
			channelKeyID = strings.TrimSpace(fullTask.ChannelKeyID)
		}
	}
	if channelID == "" {
		return channelsdto.ChannelRuntime{}, false, nil
	}
	if svc.deps.AcquireChannelRuntime != nil {
		// 后台核查严格按任务绑定的 channel_key_id（PinnedKeyID）单把解密查单，确保多 Key 渠道下命中原始提交账号。
		return svc.deps.AcquireChannelRuntime(ctx, svc.store, channelID, channelssvc.KeySelectOptions{
			PinnedKeyID: channelKeyID,
		})
	}
	if svc.deps.LoadSystemChannels == nil {
		return channelsdto.ChannelRuntime{}, false, nil
	}
	channels, err := svc.deps.LoadSystemChannels(svc.store)
	if err != nil {
		return channelsdto.ChannelRuntime{}, false, err
	}
	for _, item := range channels {
		if item.ID == channelID {
			return item, true, nil
		}
	}
	return channelsdto.ChannelRuntime{}, false, nil
}

func workflowQueryEvidence(record *generationsvc.WorkflowTaskRecord, providerID string) generationsvc.TaskQueryEvidence {
	evidence := generationsvc.TaskQueryEvidence{}
	if record != nil {
		evidence = generationsvc.DecodeTaskQueryEvidence(record.SettlementEvidenceJSON)
		evidence.TaskType = record.Type
		evidence.ModelKey = record.Model
		if evidence.ProviderRequestID == "" {
			evidence.ProviderRequestID = generationsvc.RealProviderRequestID(record.ID, kernel.FirstNonBlankRaw(providerID, record.ProviderRequestID))
		}
	}
	if providerID != "" {
		evidence.ProviderRequestID = providerID
	}
	return evidence
}

func persistedWorkflowQueryResult(record *generationsvc.WorkflowTaskRecord) generationsvc.TaskQueryResult {
	providerID := ""
	status := ""
	evidence := generationsvc.TaskQueryEvidence{}
	if record != nil {
		providerID = generationsvc.RealProviderRequestID(record.ID, record.ProviderRequestID)
		status = record.Status
		evidence = generationsvc.DecodeTaskQueryEvidence(record.SettlementEvidenceJSON)
		if evidence.ProviderRequestID == "" {
			evidence.ProviderRequestID = providerID
		}
		if !evidence.Delivered && strings.TrimSpace(record.ResultJSON) != "" && record.Status == string(taskstate.TaskStatusSucceeded) {
			evidence.Delivered = true
		}
	}
	return generationsvc.TaskQueryResult{
		Kind: generationsvc.TaskQueryTerminal, Status: status, ProviderRequestID: providerID, Evidence: evidence,
	}
}
