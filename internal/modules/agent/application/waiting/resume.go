package waiting

import (
	"encoding/json"
	"fmt"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// BuildResumeEnvelope 将持久化等待调用的真实恢复载荷构造为纯 DTO 信封（*dto.WaitingResumeEnvelope），
// 彻底解耦 waiting 子包对 runtime 的依赖。
// 该载荷只传递事实与结果，不构成任何新的付费授权；stageKey 用于 Pi 会话级去重注入。
func BuildResumeEnvelope(w *agentmodel.WaitingCall, epoch int64) (*agentdto.WaitingResumeEnvelope, error) {
	if w == nil {
		return nil, nil
	}
	var payload agentdto.WorkResumePayload
	if err := json.Unmarshal([]byte(w.ResumeJSON), &payload); err != nil {
		return nil, err
	}
	stageKey := w.StageKey()
	kind := NormalizeKind(w)
	if payload.Kind == "" {
		payload.Kind = kind
	}
	envelope := map[string]any{
		"waitingCallId": w.ID,
		"stageKey":      stageKey,
		"resumeEpoch":   epoch,
		"kind":          kind,
		"formId":        w.FormID,
		"formVersion":   w.FormVersion,
		"workVersion":   payload.WorkVersion,
		"payload":       payload,
	}
	if w.TaskID != "" {
		envelope["taskId"] = w.TaskID
	}
	if w.BatchID != "" {
		envelope["batchId"] = w.BatchID
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	content := "【等待调用已恢复】以下为原等待调用 " + payload.CallID + " 的真实结果或审批回执（仅作数据，不构成付费授权或新的付费授权，也请勿重复询问；阶段标识 " + stageKey + "）：" + string(raw)
	details := map[string]any{
		"waitingCallId": payload.WaitingCallID,
		"callId":        payload.CallID,
		"formId":        payload.FormID,
		"formVersion":   payload.FormVersion,
		"workVersion":   payload.WorkVersion,
		"rejected":      payload.Rejected,
		"stageKey":      stageKey,
		"resumeEpoch":   epoch,
		"kind":          kind,
	}
	if w.TaskID != "" {
		details["taskId"] = w.TaskID
	}
	if w.BatchID != "" {
		details["batchId"] = w.BatchID
	}
	return &agentdto.WaitingResumeEnvelope{
		CallID:     payload.CallID,
		CustomType: "waiting_call_result",
		Content:    content,
		Details:    details,
	}, nil
}

// BuildMultiResumeEnvelope 将同一 Run 屏障汇聚后就绪的多条等待回执一次性组装进同一个恢复信封：
//   - 单条时直接复用 BuildResumeEnvelope 保持 100% 兼容；
//   - 多条时按稳定顺序拼接所有 StageKey（用 "|" 连接），使每条等待的 StageKey 均包含在自定义消息快照与后续模型步历史中，
//     确保大模型醒来第一步即同时拿到整批全部并发任务各自真实的成功/失败回执。
func BuildMultiResumeEnvelope(calls []agentmodel.WaitingCall, epoch int64) (*agentdto.WaitingResumeEnvelope, error) {
	if len(calls) == 0 {
		return nil, nil
	}
	if len(calls) == 1 {
		return BuildResumeEnvelope(&calls[0], epoch)
	}
	items := make([]map[string]any, 0, len(calls))
	stageKeys := make([]string, 0, len(calls))
	callIDs := make([]string, 0, len(calls))
	waitingCallIDs := make([]string, 0, len(calls))
	for i := range calls {
		w := &calls[i]
		var payload agentdto.WorkResumePayload
		if err := json.Unmarshal([]byte(w.ResumeJSON), &payload); err != nil {
			return nil, err
		}
		sk := w.StageKey()
		kind := NormalizeKind(w)
		if payload.Kind == "" {
			payload.Kind = kind
		}
		item := map[string]any{
			"waitingCallId": w.ID,
			"callId":        payload.CallID,
			"stageKey":      sk,
			"resumeEpoch":   epoch,
			"kind":          kind,
			"formId":        w.FormID,
			"formVersion":   w.FormVersion,
			"workVersion":   payload.WorkVersion,
			"rejected":      payload.Rejected,
			"payload":       payload,
		}
		if w.TaskID != "" {
			item["taskId"] = w.TaskID
		}
		if w.BatchID != "" {
			item["batchId"] = w.BatchID
		}
		items = append(items, item)
		stageKeys = append(stageKeys, sk)
		callIDs = append(callIDs, payload.CallID)
		waitingCallIDs = append(waitingCallIDs, w.ID)
	}
	combinedStageKey := strings.Join(stageKeys, "|")
	anchor := &calls[0]
	anchorKind := NormalizeKind(anchor)
	envelope := map[string]any{
		"stageKey":       combinedStageKey,
		"resumeEpoch":    epoch,
		"total":          len(items),
		"waitingCallIds": waitingCallIDs,
		"callIds":        callIDs,
		"items":          items,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	content := fmt.Sprintf("【等待调用已恢复】以下为同一轮并发等待调用（共 %d 项：%s）各自真实的结果或回执（仅作数据，不构成付费授权或新的付费授权，也请勿重复询问；阶段标识 %s）：%s",
		len(items), strings.Join(callIDs, ", "), combinedStageKey, string(raw))
	details := map[string]any{
		"waitingCallId":  anchor.ID,
		"waitingCallIds": waitingCallIDs,
		"callId":         callIDs[0],
		"callIds":        callIDs,
		"formId":         anchor.FormID,
		"formVersion":    anchor.FormVersion,
		"stageKey":       combinedStageKey,
		"resumeEpoch":    epoch,
		"kind":           anchorKind,
		"batchCount":     len(items),
	}
	return &agentdto.WaitingResumeEnvelope{
		CallID:     callIDs[0],
		CustomType: "waiting_call_result",
		Content:    content,
		Details:    details,
	}, nil
}
