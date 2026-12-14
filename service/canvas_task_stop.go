package service

import (
	"errors"
	"strings"

	"mfncanvas/model"
	"mfncanvas/repository"
)

// StopCanvasTask 取消统一任务。workflow=true 时把客户端 ID 换成工作流任务 ID。
func StopCanvasTask(userID, kind, id string, workflow bool, source string) (bool, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		source = "canvas"
	}
	if source != "canvas" && (kind != "video" || source != "video-workbench") {
		return false, errors.New("不支持的任务来源")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, errors.New("缺少任务 ID")
	}
	if workflow {
		id = workflowTaskID(userID, kind, id)
	}
	task, changed, err := repository.CancelTaskForUser(userID, id, userID)
	if err != nil {
		return false, err
	}
	if task == nil {
		return false, nil
	}
	if changed {
		if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" {
			_ = RefundBilling(orderID, "任务已取消")
		}
		if task.Type == "canvas_text" {
			PublishCanvasTextTerminal(userID, task.ID)
		}
	}
	return changed || task.Status == model.TaskStatusCancelled, nil
}
