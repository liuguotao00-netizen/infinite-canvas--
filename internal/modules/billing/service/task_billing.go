package service

import (
	"context"
	"errors"
	"net"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/taskstate"
)

// MarkBillingRunning 把预授权账单从 reserved CAS 迁移到 running 并记录上游任务 ID。
// 已是 running 时幂等更新 provider_request_id；其他状态（终态/待核对）返回状态冲突，绝不任意覆盖。
func MarkBillingRunning(store *gorm.DB, orderID, providerRequestID string) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	extra := map[string]any{}
	if strings.TrimSpace(providerRequestID) != "" {
		extra["provider_request_id"] = strings.TrimSpace(providerRequestID)
	}
	order, err := billingrepository.NewStore(store).GetBillingOrder(orderID)
	if err != nil || order == nil {
		return err
	}
	switch order.Status {
	case billingdto.BillingStatusReserved:
		if err := billingrepository.TransitionBillingOrderTx(store, orderID, billingdto.BillingStatusReserved, billingdto.BillingStatusRunning, extra); err != nil {
			if err == billingrepository.ErrBillingStateConflict {
				// 并发下已被其他流程推进到 running/终态：重新读取后按 running 幂等处理，否则返回冲突。
				latest, readErr := billingrepository.NewStore(store).GetBillingOrder(orderID)
				if readErr != nil {
					return readErr
				}
				if latest != nil && latest.Status == billingdto.BillingStatusRunning {
					return nil
				}
				return billingrepository.ErrBillingStateConflict
			}
			return err
		}
		return nil
	case billingdto.BillingStatusRunning:
		if len(extra) == 0 {
			return nil
		}
		return billingrepository.TransitionBillingOrderTx(store, orderID, billingdto.BillingStatusRunning, billingdto.BillingStatusRunning, extra)
	default:
		return billingrepository.ErrBillingStateConflict
	}
}

// BillingFailureUncertain 仅根据类型化错误与提交阶段判断是否必须核查。
// 超时、取消、网络中断、5xx 及 408/409/425 视为结果未知；明确的上游 4xx/429 同步拒单或业务校验失败不进入资金核查。
func BillingFailureUncertain(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	if taskstate.IsDefinitiveUnsubmittedError(err) {
		return false
	}
	var upstreamErr taskstate.UpstreamHTTPStatusError
	if errors.As(err, &upstreamErr) && upstreamErr != nil {
		return true
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		if taskstate.IsDefinitiveRejectionStatus(appErr.Status) {
			return false
		}
		if appErr.Status >= 500 || appErr.Status == 408 || appErr.Status == 409 || appErr.Status == 425 {
			return true
		}
		return appErr.Retryable
	}
	return true
}
