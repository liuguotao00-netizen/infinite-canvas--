package tools

import (
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// applyAudioMediaMetadata 将音频生成调用的音色与指令覆盖写入节点 metadata。
func applyAudioMediaMetadata(metadata, args map[string]any) {
	if value := stringArg(args, "voice"); value != "" {
		metadata["audioVoice"] = value
	}
	if value := stringArg(args, "instructions"); value != "" {
		metadata["audioInstructions"] = value
	}
}

// audioSpecOptions 提取音频节点生成合同中的专属参数项。
func audioSpecOptions(metadata map[string]any) map[string]any {
	options := map[string]any{}
	for _, key := range []string{"audioVoice", "audioMode", "audioFormat", "audioSpeed", "audioLanguage", "audioDialect", "audioInstructions"} {
		if value := stringValue(metadata[key]); value != "" {
			options[key] = value
		}
	}
	return options
}

// ReconcileMedia 仅对账既有尝试。无论任务是否绑定成功、是否已终态，此路径绝不调用创建端口。
func (r *Registry) ReconcileMedia(execCtx *ExecContext, nodeID, attempt, bound string) (map[string]any, bool, error) {
	result := map[string]any{"ok": false, "submitted": false, "reused": true, "nodeId": nodeID, "clientTaskId": attempt, "taskId": bound, "retryable": false, "requiredAction": agentdto.RequiredActionReview}
	id, err := r.deps.media.AgentMediaTaskID(execCtx.Ctx, execCtx.UserID, execCtx.ProjectID, nodeID, attempt)
	if err != nil || id == "" || (bound != "" && bound != id) {
		result["code"] = "task_unconfirmed"
		result["message"] = "任务归属尚未确认，禁止重新提交"
		return result, false, nil
	}
	result["taskId"] = id
	task, err := r.deps.media.GetTask(execCtx.Ctx, execCtx.UserID, id)
	if err != nil || task.TaskID != id {
		result["code"] = "task_unconfirmed"
		return result, false, nil
	}
	result["upstreamStatus"] = task.Status
	result["billing"] = task.Billing
	result["taskFacts"] = task.TaskFacts
	if fact := mediaMaterializationFact(task.Result, task.Text); fact != nil {
		result["materialization"] = fact
	}
	deliveredMedia := extractMediaFields(task.Result, task.Text)
	if taskSuccessStatus(task.Status) && len(deliveredMedia) > 0 {
		// 无论目标是否仍可写回，已交付结果与回执都随对账回执保留，供解锁、换回目标后恢复，禁止因此重新建单。
		attachDeliveredMediaResult(result, nodeID, id, task.Status, task.Result, task.Text)
	}
	snap, readErr := r.deps.canvas.GetProject(execCtx.Ctx, execCtx.UserID, execCtx.ProjectID)
	if readErr != nil {
		result["code"] = "canvas_read_failed"
		return result, false, nil
	}
	node := findNode(snap.Nodes, nodeID)
	if node == nil {
		result["code"] = "node_removed"
		result["writeback"] = map[string]any{"state": "failed", "nodeId": nodeID, "taskId": id}
		return result, false, nil
	}
	meta := metadataOf(node)
	if stringValue(meta["clientTaskId"]) != attempt || (stringValue(meta["taskId"]) != "" && stringValue(meta["taskId"]) != id) {
		result["code"] = "ownership_changed"
		result["writeback"] = map[string]any{"state": "failed", "nodeId": nodeID, "taskId": id}
		return result, false, nil
	}
	if task.Status == "succeeded" && stringValue(meta["taskId"]) == id && meta["status"] == "success" && (stringValue(meta["content"]) != "" || stringValue(meta["assetId"]) != "") {
		result["ok"] = true
		result["completed"] = true
		result["status"] = "success"
		result["writeback"] = map[string]any{"state": "committed", "nodeId": nodeID, "taskId": id}
		if receipt := mediaDeliveryReceipt(nodeID, id, deliveredMedia); receipt != nil {
			result["deliveryReceipt"] = deliveryReceiptValue(receipt)
		}
		delete(result, "requiredAction")
		return result, false, nil
	}
	fields := map[string]any{"taskId": id, "status": "loading", "taskUpdatedAt": nowRFC3339(), "taskFacts": task.TaskFacts, "billing": task.Billing}
	switch task.Status {
	case "succeeded":
		if len(deliveredMedia) == 0 {
			result["code"] = "media_missing"
			return result, false, nil
		}
		for k, v := range deliveredMedia {
			fields[k] = v
			result[k] = v
		}
		fields["status"] = "success"
		fields["progress"] = 100
		result["completed"] = true
	case "failed", "cancelled":
		fields["status"] = "error"
		fields["errorDetails"] = task.Error
		result["code"] = "generation_failed"
	default:
		result["inProgress"] = true
		result["ok"] = true
		return result, false, nil
	}
	if err := r.writeMediaNodeState(execCtx, nodeID, attempt, id, fields); err != nil {
		delete(result, "completed")
		result["ok"] = false
		msg := err.Error()
		switch {
		case strings.Contains(msg, "state_conflict") || strings.Contains(msg, "归属已变化"):
			result["code"] = "ownership_changed"
		case strings.Contains(msg, "not_found") || strings.Contains(msg, "不存在"):
			result["code"] = "node_removed"
		case strings.Contains(msg, "locked") || strings.Contains(msg, "锁定"):
			result["code"] = "node_locked"
		default:
			result["code"] = "canvas_writeback_failed"
		}
		result["message"] = msg
		result["writeback"] = map[string]any{"state": "failed", "nodeId": nodeID, "taskId": id}
		return result, false, nil
	}
	result["ok"] = fields["status"] != "error"
	result["status"] = fields["status"]
	if assetID := stringValue(fields["assetId"]); assetID != "" {
		result["assetId"] = assetID
	}
	result["writeback"] = map[string]any{"state": "committed", "nodeId": nodeID, "taskId": id}
	if task.Status == "succeeded" {
		if receipt := mediaDeliveryReceipt(nodeID, id, deliveredMedia); receipt != nil {
			result["deliveryReceipt"] = deliveryReceiptValue(receipt)
		}
	}
	delete(result, "requiredAction")
	return result, false, nil
}
