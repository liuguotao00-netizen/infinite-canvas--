package service

import (
	"errors"
	"strings"

	"mfncanvas/model"
	"mfncanvas/repository"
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