package application

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	generationsvc "mfncanvas/internal/modules/generation/service"
)

// PrepareWorkflowBillingSettlement 工作流终态结算前写入用量证据（不执行结算）。
func (svc Service) PrepareWorkflowBillingSettlement(store *gorm.DB, userID, taskID, billingOrderID string) error {
	billingOrderID = strings.TrimSpace(billingOrderID)
	if billingOrderID == "" {
		return nil
	}
	if svc.deps.GetBillingOrder == nil {
		return errors.New("账单查询未初始化")
	}
	order, err := svc.deps.GetBillingOrder(store, billingOrderID)
	if err != nil {
		return err
	}
	if order == nil {
		return errors.New("账单不存在")
	}
	userID = strings.TrimSpace(userID)
	taskID = strings.TrimSpace(taskID)
	switch order.BillingMode {
	case "image_usage":
		if !strings.HasPrefix(taskID, "wf-image-") {
			return errors.New("图片账单缺少工作流图片任务")
		}
		if svc.deps.RecordWorkflowImageBillingUsage == nil {
			return errors.New("图片计费用量写入未初始化")
		}
		return svc.deps.RecordWorkflowImageBillingUsage(store, billingOrderID, userID, taskID, order.Quantity)
	case "token":
		body := svc.workflowTaskResponseBody(store, userID, taskID)
		if body == "" {
			return errors.New("缺少上游响应，无法记录 Token 用量")
		}
		if svc.deps.RecordBillingTokenUsage == nil {
			return errors.New("Token 用量写入未初始化")
		}
		return svc.deps.RecordBillingTokenUsage(store, billingOrderID, []byte(body))
	}
	return nil
}

func (svc Service) workflowTaskResponseBody(store *gorm.DB, userID, taskID string) string {
	record, found, err := generationsvc.GetWorkflowTaskRecordForUser(store, userID, taskID)
	if err != nil || !found || record == nil {
		return ""
	}
	return generationsvc.TaskUpstreamBody(record)
}

func (svc Service) linkBillingOrderTaskID(store *gorm.DB, billingOrderID, taskID string) error {
	if strings.TrimSpace(billingOrderID) == "" || strings.TrimSpace(taskID) == "" || svc.deps.UpdateBillingOrderTaskID == nil {
		return nil
	}
	return svc.deps.UpdateBillingOrderTaskID(store, billingOrderID, taskID)
}
