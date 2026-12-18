package service

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type BillingBatchFailure struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

type BillingBatchResult struct {
	ResolvedCount int                   `json:"resolvedCount"`
	Failed        []BillingBatchFailure `json:"failed"`
}

// AdminBillingOrderList 管理端账单分页结果。
type AdminBillingOrderList struct {
	Orders []AdminBillingOrderItem `json:"orders"`
	Total  int64                   `json:"total"`
}

func ListAdminBillingOrders(status, keyword string, page, pageSize int) (AdminBillingOrderList, error) {
	status = strings.TrimSpace(status)
	if status == "" {
		status = "review"
	}
	items, usernames, total, err := repository.ListBillingOrders(status, strings.TrimSpace(keyword), page, pageSize)
	if err != nil {
		return AdminBillingOrderList{}, err
	}
	return AdminBillingOrderList{Orders: marshalAdminBillingOrders(items, usernames), Total: total}, nil
}

func ResolveBillingOrder(actorUserID, orderID, action, note string) error {
	note = strings.TrimSpace(note)
	if note == "" {
		return errors.New("请填写核对依据")
	}
	actorUserID = strings.TrimSpace(actorUserID)
	order, err := repository.GetBillingOrder(orderID)
	if err != nil {
		return err
	}
	if order == nil {
		return errors.New("账单不存在")
	}
	if order.Status != model.BillingStatusUncertain && order.Status != model.BillingStatusRunning && order.Status != model.BillingStatusReserved {
		return repository.ErrBillingNotReviewable
	}
	switch strings.TrimSpace(action) {
	case "refund":
		if err := RefundBilling(orderID, note); err != nil {
			return err
		}
	case "settle":
		if err := SettleBilling(orderID, ""); err != nil {
			return err
		}
	default:
		return repository.ErrBillingNotReviewable
	}
	if actorUserID == "" {
		return errors.New("缺少核对人")
	}
	return repository.RecordBillingResolution(orderID, actorUserID, note)
}

func ResolveBillingOrders(actorUserID string, ids []string, action, note string) (BillingBatchResult, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return BillingBatchResult{}, errors.New("请填写核对依据")
	}
	action = strings.TrimSpace(action)
	if action != "settle" && action != "refund" {
		return BillingBatchResult{}, repository.ErrBillingNotReviewable
	}
	seen := map[string]struct{}{}
	clean := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return BillingBatchResult{}, errors.New("计费订单 ID 无效")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return BillingBatchResult{}, errors.New("请选择要处理的计费订单")
	}
	if len(clean) > 100 {
		return BillingBatchResult{}, errors.New("单次最多处理 100 条计费订单")
	}
	result := BillingBatchResult{Failed: []BillingBatchFailure{}}
	for _, id := range clean {
		if err := ResolveBillingOrder(actorUserID, id, action, note); err != nil {
			result.Failed = append(result.Failed, BillingBatchFailure{ID: id, Message: err.Error()})
			continue
		}
		result.ResolvedCount++
	}
	return result, nil
}
