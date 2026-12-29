package tools

import (
	"errors"
	"fmt"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

// resolveVideoSeconds 解析规范视频生成秒数，优先级为预检规范值 > 工具显式参数 > 当前偏好。
func resolveVideoSeconds(args, normalized map[string]any, pref agentdto.MediaPreference) int {
	if normalized != nil {
		if value, ok := metadataIntValue(normalized, "videoSeconds"); ok && value > 0 {
			return value
		}
	}
	if value, ok := intArg(args, "seconds"); ok && value > 0 {
		return value
	}
	if pref.Seconds > 0 {
		return pref.Seconds
	}
	return 0
}

// applyVideoMediaMetadata 将视频生成调用的时长与音频开关覆盖写入节点 metadata。
func applyVideoMediaMetadata(metadata, args map[string]any, seconds int) {
	if seconds > 0 {
		metadata["seconds"] = fmt.Sprintf("%d", seconds)
		metadata["videoSeconds"] = seconds
	}
	if value, ok := boolArg(args, "generateAudio"); ok {
		metadata["generateAudio"] = fmt.Sprintf("%t", value)
	}
}

// videoSpecOptions 提取视频节点生成合同中的专属参数项。
func videoSpecOptions(metadata map[string]any) map[string]any {
	options := map[string]any{}
	if value := stringValue(metadata["size"]); value != "" {
		options["size"] = value
	}
	if value, ok := metadataIntValue(metadata, "videoSeconds"); ok {
		options["durationSeconds"] = value
	} else if value, ok := metadataIntValue(metadata, "seconds"); ok {
		options["durationSeconds"] = value
	}
	if value := stringValue(metadata["vquality"]); value != "" {
		options["resolution"] = value
	}
	if value, ok := metadataBoolValue(metadata, "generateAudio"); ok {
		options["generateAudio"] = value
	} else if value, ok := metadataBoolValue(metadata, "videoGenerateAudio"); ok {
		options["generateAudio"] = value
	}
	if value, ok := metadataBoolValue(metadata, "watermark"); ok {
		options["watermark"] = value
	}
	return options
}

// SubmitApproved 只接受从服务端冻结记录恢复的请求，禁止再次解析默认模型；免单模式（Price.IsFree()）合法放行 0 积分建单。
func (r *Registry) SubmitApproved(execCtx *ExecContext, name string, taskReq agentdto.MediaTaskRequest) (map[string]any, bool, error) {
	if taskReq.Price == nil || taskReq.Price.Amount < 0 || (taskReq.Price.Amount == 0 && !taskReq.Price.IsFree()) || taskReq.UserID != execCtx.UserID || taskReq.ProjectID != execCtx.ProjectID {
		return nil, false, fmt.Errorf("授权归属或报价错误")
	}
	return r.submitPrepared(execCtx, name, taskReq, map[string]any{"id": taskReq.NodeID, "type": taskReq.Mode, "metadata": map[string]any{}}, nil, nil, taskReq.NodeID, taskReq.Prompt, taskReq.Mode, taskReq.VideoSeconds)
}

func (r *Registry) submitPrepared(execCtx *ExecContext, name string, taskReq agentdto.MediaTaskRequest, createdNode map[string]any, createdNodeIDs, connectionIDs []string, reuseNodeID, title, targetType string, seconds int) (map[string]any, bool, error) {
	nodeID, attemptID := taskReq.NodeID, taskReq.ClientTaskID
	taskID := ""
	var bindErr error
	onTaskCreated := func(id string) {
		taskID = id
		if execCtx.OnTaskCreated != nil {
			execCtx.OnTaskCreated(id)
		}
		bindErr = r.writeMediaNodeState(execCtx, nodeID, attemptID, id, map[string]any{"status": "loading", "taskId": id, "taskUpdatedAt": nowRFC3339()})
	}
	taskResult, taskErr := r.deps.media.CreateAndWaitTask(execCtx.Ctx, taskReq, onTaskCreated)
	if taskID == "" && taskResult.TaskID != "" {
		onTaskCreated(taskResult.TaskID)
	}
	attachSeconds := func(result map[string]any) map[string]any {
		if seconds > 0 {
			result["seconds"] = seconds
		}
		return result
	}
	writeFailure := func(err error) (map[string]any, bool, error) {
		result := map[string]any{
			"ok": false, "code": "canvas_writeback_failed", "submitted": taskID != "", "upstreamStatus": taskResult.Status,
			"requiredAction": agentdto.RequiredActionReview, "retryable": false, "message": err.Error(), "nodeId": nodeID,
			"taskId": taskID, "clientTaskId": attemptID, "taskFacts": taskResult.TaskFacts, "billing": taskResult.Billing,
			"writeback": map[string]any{"state": "failed", "nodeId": nodeID, "taskId": taskID},
		}
		if fact := mediaMaterializationFact(taskResult.Result, taskResult.Text); fact != nil {
			result["materialization"] = fact
		}
		// 已交付的任务即使目标锁定、换源或删除也保留真实回执与可恢复结果；绝不覆盖目标或重新提交任务。
		attachDeliveredMediaResult(result, nodeID, taskID, taskResult.Status, taskResult.Result, taskResult.Text)
		return attachSeconds(result), false, nil
	}
	if taskID != "" && execCtx.MediaBudget != nil {
		execCtx.MediaBudget.Commit(name, seconds)
	}
	if bindErr != nil {
		return writeFailure(bindErr)
	}
	if taskResult.TaskID != "" && taskResult.TaskID != taskID {
		return writeFailure(fmt.Errorf("返回任务与绑定任务不匹配"))
	}
	if taskErr != nil {
		if taskID == "" && taskResult.TaskID == "" {
			// 建单事务在创建任务前明确失败（退款/预算/权限/报价变化）：未提交上游，也不得标记结果未知。
			result := map[string]any{
				"ok": false, "code": "task_create_failed", "submitted": false, "retryable": false,
				"requiredAction": "report_to_user", "message": taskErr.Error(), "nodeId": nodeID, "clientTaskId": attemptID,
			}
			var appErr *kernel.AppError
			if errors.As(taskErr, &appErr) && appErr != nil {
				if appErr.Reason != "" {
					result["code"] = string(appErr.Reason)
				}
				if strings.TrimSpace(appErr.Message) != "" {
					result["message"] = appErr.Message
				}
			}
			return attachSeconds(result), false, nil
		}
		// 等待失败不证明上游没有提交，保留占用，禁止自动退款或重发。
		return attachSeconds(map[string]any{
			"ok": false, "code": "generation_uncertain", "retryable": false, "requiredAction": agentdto.RequiredActionReview,
			"message": taskErr.Error(), "taskId": taskID, "nodeId": nodeID, "clientTaskId": attemptID,
			"submitted": taskID != "",
		}), false, nil
	}
	taskResult.TaskID = taskID
	status := strings.ToLower(strings.TrimSpace(taskResult.Status))
	if status != "succeeded" && status != "success" && status != "completed" && status != "failed" && status != "cancelled" {
		// 长视频/图片生成可能运行数分钟，提交成功后立即返回运行中回执，由恢复 worker 和画布任务同步继续观察。
		fields := map[string]any{
			"status": "loading", "taskId": taskID, "taskUpdatedAt": nowRFC3339(),
			"taskFacts": taskResult.TaskFacts, "billing": taskResult.Billing,
		}
		if err := r.writeMediaNodeState(execCtx, nodeID, attemptID, taskID, fields); err != nil {
			return writeFailure(err)
		}
		return attachSeconds(map[string]any{
			"ok": true, "submitted": true, "inProgress": true, "nodeId": nodeID, "reused": reuseNodeID != "",
			"createdNodeIds": createdNodeIDs, "connectionIds": connectionIDs,
			"type": targetType, "status": "loading", "taskId": taskID, "clientTaskId": attemptID,
			"taskFacts": taskResult.TaskFacts, "billing": taskResult.Billing,
			"writeback": map[string]any{"state": "pending", "nodeId": nodeID, "taskId": taskID},
			"message":   "生成任务已提交，正在运行",
		}), false, nil
	}
	if taskResult.Status == "failed" || taskResult.Status == "cancelled" {
		code := kernel.FirstNonBlankRaw(taskResult.ErrorCode, "generation_failed")
		message := kernel.FirstNonBlankRaw(taskResult.Error, "生成失败")
		if err := r.writeMediaNodeState(execCtx, nodeID, attemptID, taskID, map[string]any{
			"status": "error", "errorDetails": message, "taskFacts": taskResult.TaskFacts, "billing": taskResult.Billing,
		}); err != nil {
			return writeFailure(err)
		}
		return attachSeconds(map[string]any{
			"ok": false, "code": code, "errorClass": "upstream_failure", "reused": reuseNodeID != "",
			"submitted": true, "retryable": taskResult.Status == "cancelled", "requiredAction": "report_to_user",
			"message": message, "nodeId": nodeID, "createdNodeIds": createdNodeIDs,
			"connectionIds": connectionIDs, "taskId": taskResult.TaskID,
			"status": taskResult.Status, "upstreamStatus": taskResult.Status,
			"taskFacts": taskResult.TaskFacts, "billing": taskResult.Billing,
			"writeback": map[string]any{"state": "committed", "nodeId": nodeID, "taskId": taskResult.TaskID},
		}), false, nil
	}

	// 3) 终态结果回写节点 metadata。
	mediaFields := extractMediaFields(taskResult.Result, taskResult.Text)
	materialization := mediaMaterializationFact(taskResult.Result, taskResult.Text)
	if len(mediaFields) == 0 {
		failure, _, _ := writeFailure(fmt.Errorf("生成结果没有写入素材库，请按任务核对"))
		if materialization != nil {
			failure["materialization"] = materialization
		}
		return failure, false, nil
	}
	writeFields := map[string]any{
		"status": "success", "taskId": taskResult.TaskID, "errorDetails": nil,
		"taskFacts": taskResult.TaskFacts, "billing": taskResult.Billing,
		"progress": 100, "taskUpdatedAt": nowRFC3339(),
	}
	for key, value := range mediaFields {
		writeFields[key] = value
	}
	if err := r.writeMediaNodeState(execCtx, nodeID, attemptID, taskID, writeFields); err != nil {
		return writeFailure(err)
	}
	result := map[string]any{
		"ok": true, "submitted": true, "nodeId": nodeID, "reused": reuseNodeID != "",
		"createdNodeIds": createdNodeIDs, "connectionIds": connectionIDs,
		"type": targetType, "status": "success", "taskId": taskResult.TaskID,
		"taskFacts": taskResult.TaskFacts, "billing": taskResult.Billing,
		"writeback": map[string]any{"state": "committed", "nodeId": nodeID, "taskId": taskResult.TaskID},
		"node": map[string]any{
			"id": nodeID, "type": targetType, "title": title, "status": "success",
			"taskId": taskResult.TaskID, "node": nodeSummary(mergeNodeWithFields(createdNode, writeFields)),
		},
	}
	if materialization != nil {
		result["materialization"] = materialization
	}
	for key, value := range mediaFields {
		result[key] = value
	}
	if receipt := mediaDeliveryReceipt(nodeID, taskResult.TaskID, mediaFields); receipt != nil {
		result["deliveryReceipt"] = deliveryReceiptValue(receipt)
	}
	return attachSeconds(result), false, nil
}
