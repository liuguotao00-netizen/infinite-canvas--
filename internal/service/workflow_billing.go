package service

import (
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// PrepareWorkflowBillingSettlement 工作流终态结算前写入用量证据（不执行结算）。
func PrepareWorkflowBillingSettlement(userID, taskID, billingOrderID string) error {
	billingOrderID = strings.TrimSpace(billingOrderID)
	if billingOrderID == "" {
		return nil
	}
	order, err := repository.GetBillingOrder(billingOrderID)
	if err != nil {
		return err
	}
	if order == nil {
		return errors.New("账单不存在")
	}
	userID = strings.TrimSpace(userID)
	taskID = strings.TrimSpace(taskID)
	switch order.BillingMode {
	case model.BillingModeImageUsage:
		if !strings.HasPrefix(taskID, "wf-image-") {
			return errors.New("图片账单缺少工作流图片任务")
		}
		task, found, err := repository.GetTaskForUser(userID, taskID)
		if err != nil {
			return err
		}
		if !found || task == nil {
			return errors.New("图片任务不存在")
		}
		usage := BuildImageBillingUsageFromTask(task, order.Quantity)
		if usage == nil {
			return errors.New("无法构造图片用量")
		}
		return RecordImageBillingUsage(billingOrderID, usage)
	case model.BillingModeToken:
		body := workflowTaskResponseBody(userID, taskID)
		if body == "" {
			return errors.New("缺少上游响应，无法记录 Token 用量")
		}
		return RecordBillingTokenUsage(billingOrderID, []byte(body))
	}
	return nil
}

func workflowTaskResponseBody(userID, taskID string) string {
	task, found, err := repository.GetTaskForUser(userID, taskID)
	if err != nil || !found || task == nil {
		return ""
	}
	return taskUpstreamBody(task)
}

func taskUpstreamBody(task *model.Task) string {
	if task == nil {
		return ""
	}
	raw := strings.TrimSpace(task.ResultJSON)
	if raw == "" {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload == nil {
		return raw
	}
	if resp, ok := payload["response"]; ok && resp != nil {
		switch typed := resp.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		default:
			encoded, err := json.Marshal(typed)
			if err == nil && len(encoded) > 0 && string(encoded) != "null" {
				return string(encoded)
			}
		}
	}
	return raw
}

func workflowAudioDurationMs(userID, taskID string) (int64, error) {
	if !strings.HasPrefix(taskID, "wf-audio-") {
		return 0, errors.New("非音频工作流任务")
	}
	task, found, err := repository.GetTaskForUser(userID, taskID)
	if err != nil {
		return 0, err
	}
	if !found || task == nil {
		return 0, errors.New("音频任务不存在")
	}
	ms := parseAudioDurationMs(taskUpstreamBody(task))
	if ms <= 0 {
		return 0, errors.New("音频实际时长不可用，无法按秒结算")
	}
	return ms, nil
}

func parseAudioDurationMs(responseBody string) int64 {
	responseBody = strings.TrimSpace(responseBody)
	if responseBody == "" {
		return 0
	}
	var payload struct {
		Duration        float64 `json:"duration"`
		DurationSeconds float64 `json:"duration_seconds"`
		DurationMs      float64 `json:"duration_ms"`
	}
	if json.Unmarshal([]byte(responseBody), &payload) != nil {
		return 0
	}
	if payload.DurationMs > 0 {
		return int64(payload.DurationMs)
	}
	if payload.DurationSeconds > 0 {
		return int64(payload.DurationSeconds * 1000)
	}
	if payload.Duration > 0 {
		if payload.Duration > 3600 {
			return int64(payload.Duration)
		}
		return int64(payload.Duration * 1000)
	}
	return 0
}

func linkBillingOrderTaskID(billingOrderID, taskID string) {
	if strings.TrimSpace(billingOrderID) == "" || strings.TrimSpace(taskID) == "" {
		return
	}
	_ = repository.UpdateBillingOrderTaskID(billingOrderID, taskID)
}

func settleWorkflowBilling(userID, taskID, billingOrderID, providerRequestID string) error {
	if err := PrepareWorkflowBillingSettlement(userID, taskID, billingOrderID); err != nil {
		return err
	}
	order, err := repository.GetBillingOrder(billingOrderID)
	if err != nil {
		return err
	}
	if order != nil && order.BillingMode == model.BillingModePerSecond && order.Capability == "audio" {
		ms, err := workflowAudioDurationMs(userID, taskID)
		if err != nil {
			return err
		}
		return SettleBillingWithAudioDuration(billingOrderID, providerRequestID, ms)
	}
	return SettleBilling(billingOrderID, providerRequestID)
}
