package service

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// taskBillingCoordinator 对齐影策：任务生命周期内的计费状态迁移统一入口。
type taskBillingCoordinator struct{}

func taskBilling() *taskBillingCoordinator {
	return &taskBillingCoordinator{}
}

func MarkBillingRunning(orderID, providerRequestID string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	extra := map[string]any{}
	if strings.TrimSpace(providerRequestID) != "" {
		extra["provider_request_id"] = providerRequestID
	}
	return repository.MarkBillingOrderStatus(orderID, model.BillingStatusRunning, extra)
}

func (c *taskBillingCoordinator) SettleBilling(orderID, providerRequestID string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	order, err := repository.GetBillingOrder(orderID)
	if err != nil {
		return err
	}
	if order != nil {
		if order.Status == model.BillingStatusSettled {
			return nil
		}
		if order.Status == model.BillingStatusRefunded {
			return c.RestoreRefundedBilling(orderID, providerRequestID)
		}
	}
	return repository.SettleBillingOrder(orderID, providerRequestID)
}

func (c *taskBillingCoordinator) RefundBilling(orderID, errorText string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	return repository.RefundBillingOrder(orderID, errorText)
}

func (c *taskBillingCoordinator) MarkBillingUncertain(orderID, errorText string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	errorText = strings.TrimSpace(errorText)
	if errorText == "" {
		errorText = "结算待核对"
	}
	return repository.MarkBillingOrderStatus(orderID, model.BillingStatusUncertain, map[string]any{
		"error_text": errorText, "note": errorText,
	})
}

func (c *taskBillingCoordinator) RestoreRefundedBilling(orderID, providerRequestID string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	return repository.RestoreRefundedBillingOrder(orderID, providerRequestID)
}

// BillingFailureRequiresReview 判断失败后应进入待核对，而不是直接退款。
// 上游已明确失败时，错误文本里的 timeout 仍可能只是供应商自述；mfn 没有独立的终态错误类型，
// 因此网络类字样一律视为不明确。成功创建日志按账单 ID 查询。
func (c *taskBillingCoordinator) BillingFailureRequiresReview(orderID, taskID string, err error) bool {
	if strings.TrimSpace(orderID) == "" {
		return false
	}
	_ = strings.TrimSpace(taskID)
	if billingFailureUncertain(err) {
		return true
	}
	order, orderErr := repository.GetBillingOrder(orderID)
	if orderErr != nil || order == nil || order.Status == model.BillingStatusUncertain {
		return true
	}
	if order.BillingMode == model.BillingModeImageUsage {
		var upstream protocolHTTPStatusError
		if errors.As(err, &upstream) {
			return true
		}
	}
	hasSuccessfulCall, logErr := repository.BillingOrderHasSuccessfulCreate(orderID)
	return logErr != nil || hasSuccessfulCall
}

func billingFailureUncertain(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"524", "timeout", "超时", "deadline exceeded", "context canceled", "connection reset", "unexpected eof", "broken pipe"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// SettleBilling 对外结算入口（账单 ID + 上游请求 ID）。
func SettleBilling(orderID, providerRequestID string) error {
	return taskBilling().SettleBilling(orderID, providerRequestID)
}

func RefundBilling(orderID, note string) error {
	return taskBilling().RefundBilling(orderID, note)
}

func RestoreRefundedBilling(orderID, providerRequestID string) error {
	return taskBilling().RestoreRefundedBilling(orderID, providerRequestID)
}

func SettleBillingWithAudioDuration(orderID, providerRequestID string, durationMs int64) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	order, err := repository.GetBillingOrder(orderID)
	if err != nil {
		return err
	}
	if order != nil {
		if order.Status == model.BillingStatusSettled {
			return nil
		}
		if order.Status == model.BillingStatusRefunded {
			return RestoreRefundedBilling(orderID, providerRequestID)
		}
	}
	return repository.SettleBillingOrderWithAudioDuration(orderID, providerRequestID, durationMs)
}

// SettleBillingOrder 代理/同步路径：结算失败时标记 uncertain。
func SettleBillingOrder(orderID string) error {
	err := SettleBilling(orderID, "")
	if err == nil {
		return nil
	}
	if errors.Is(err, repository.ErrBillingUsageUnavailable) || strings.Contains(err.Error(), "待核对") {
		_ = MarkBillingUncertain(orderID, err.Error())
		return err
	}
	_ = MarkBillingUncertain(orderID, err.Error())
	return err
}
