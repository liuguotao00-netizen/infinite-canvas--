package service

import (
	"context"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/shared/taskreview"
)

// CountUncertainBillingOrders 返回当前处于 uncertain（待人工核对）状态的账单总数，供 /metrics 观测。
func CountUncertainBillingOrders(ctx context.Context, store *gorm.DB) (int64, error) {
	return billingrepository.NewStore(store).WithContext(ctx).CountBillingOrdersByStatus(billingdto.BillingStatusUncertain)
}

func ListAdminBillingOrders(store *gorm.DB, failedTaskIDs func(*gorm.DB, bool) *gorm.DB, snapshots TaskSnapshotReader, status, keyword string, page, pageSize int) (AdminBillingOrderList, error) {
	if err := requireTaskSnapshots(snapshots); err != nil {
		return AdminBillingOrderList{}, err
	}
	status = strings.TrimSpace(status)
	if status == "" {
		status = "review"
	}
	directory, err := userDirectory(store)
	if err != nil {
		return AdminBillingOrderList{}, err
	}
	items, usernames, total, err := billingrepository.NewStore(store).ListBillingOrders(failedTaskIDs(store, false), directory, status, strings.TrimSpace(keyword), page, pageSize)
	if err != nil {
		return AdminBillingOrderList{}, err
	}
	taskIDs := make([]string, 0, len(items))
	for _, item := range items {
		if id := strings.TrimSpace(item.TaskID); id != "" {
			taskIDs = append(taskIDs, id)
		}
	}
	loaded, err := snapshots.Load(store, taskIDs)
	if err != nil {
		return AdminBillingOrderList{}, err
	}
	orders := MarshalAdminBillingOrders(items, usernames)
	for i := range orders {
		var task *taskreview.Snapshot
		if snap, ok := loaded[strings.TrimSpace(orders[i].TaskID)]; ok {
			copied := snap
			task = &copied
		}
		decision := decideBillingReview(&orders[i].BillingOrder, task)
		orders[i].ReviewVersion = decision.ReviewVersion
		orders[i].AllowedActions = decision.AllowedActions
		orders[i].BlockedReason = decision.BlockedReason
		orders[i].TaskStatus = decision.TaskStatus
		orders[i].TaskActive = decision.TaskActive
		orders[i].ProviderSubmitted = decision.ProviderSubmitted
		orders[i].Delivered = decision.Delivered
		orders[i].EvidenceAvailable = decision.EvidenceAvailable
		orders[i].ReviewReason = decision.ReviewReason
		orders[i].BillingUnit = decision.BillingUnit
	}
	return AdminBillingOrderList{Orders: orders, Total: total}, nil
}
