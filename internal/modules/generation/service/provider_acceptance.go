package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	generationrepository "mfncanvas/internal/modules/generation/repository"
)

// BindAcceptedProviderRequest 在上游实际受理后，把真实上游任务号同时写入任务与账单。
// 空 ID 直接忽略，绝不使用内部 task.ID 伪造；任务与账单更新落在同一事务。
func BindAcceptedProviderRequest(store *gorm.DB, taskID, providerRequestID string) error {
	taskID = strings.TrimSpace(taskID)
	providerRequestID = strings.TrimSpace(providerRequestID)
	if store == nil || taskID == "" || providerRequestID == "" {
		return nil
	}
	return store.Transaction(func(tx *gorm.DB) error {
		repo := generationrepository.NewStore(tx)
		task, err := repo.GetTask(taskID)
		if err != nil {
			return err
		}
		if task == nil {
			return errors.New("任务不存在")
		}
		existing := strings.TrimSpace(task.ProviderRequestID)
		if existing != "" && existing != providerRequestID {
			return generationrepository.ErrTaskStateConflict
		}
		if err := repo.MarkProviderDispatchAccepted(taskID, providerRequestID); err != nil {
			return err
		}
		if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" {
			return billingsvc.MarkBillingRunning(tx, orderID, providerRequestID)
		}
		return nil
	})
}

// BindAcceptedProviderRequestForLease 是统一任务 worker 绑定真实上游 ID 的严格入口：
// CAS 要求任务仍运行、租约归当前 owner 且未过期、已有上游 ID 为空或相同；失租返回 ErrTaskStateConflict，
// 旧代次不得在丢失租约后覆盖任务/账单。
func BindAcceptedProviderRequestForLease(store *gorm.DB, taskID, owner, providerRequestID string) error {
	taskID = strings.TrimSpace(taskID)
	providerRequestID = strings.TrimSpace(providerRequestID)
	if store == nil || taskID == "" || providerRequestID == "" {
		return nil
	}
	return store.Transaction(func(tx *gorm.DB) error {
		repo := generationrepository.NewStore(tx)
		task, err := repo.GetTask(taskID)
		if err != nil {
			return err
		}
		if task == nil {
			return errors.New("任务不存在")
		}
		if err := repo.MarkProviderDispatchAcceptedForLease(taskID, owner, providerRequestID); err != nil {
			return err
		}
		if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" {
			return billingsvc.MarkBillingRunning(tx, orderID, providerRequestID)
		}
		return nil
	})
}
